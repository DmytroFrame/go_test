package main

import (
	"encoding/json"
	"log"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"
)

var emailRegex = regexp.MustCompile(`^[a-zA-Z0-9._%+-]+@[a-zA-Z0-9.-]+\.[a-zA-Z]{2,}$`)
var serverStartTime = time.Now()

type Server struct {
	dataStore *DataStore
}

type loggingResponseWriter struct {
	http.ResponseWriter
	statusCode int
}

func NewServer(dataStore *DataStore) *Server {
	return &Server{
		dataStore: dataStore,
	}
}

func requestLogger(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()

		wrappedWriter := &loggingResponseWriter{ResponseWriter: w, statusCode: http.StatusOK}

		next.ServeHTTP(wrappedWriter, r)

		log.Printf(
			"[%s] %s -> %d (%s)",
			r.Method,
			r.URL.Path,
			wrappedWriter.statusCode,
			time.Since(start),
		)
	})
}

func validateMethod(allowedMethod string, next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != allowedMethod {
			http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
			return
		}
		next(w, r)
	}
}

func (lrw *loggingResponseWriter) WriteHeader(code int) {
	lrw.statusCode = code
	lrw.ResponseWriter.WriteHeader(code)
}

func (s *Server) setupRoutes() {
	http.HandleFunc("/health", validateMethod(http.MethodGet, s.handleHealth))
	http.HandleFunc("/api/users/", validateMethod(http.MethodGet, s.handleUserByID))
	http.HandleFunc("/api/users", s.handleUsers)
	http.HandleFunc("/api/tasks", s.handleTasks)
	http.HandleFunc("/api/tasks/", s.handleTaskByID)
	http.HandleFunc("/api/stats", validateMethod(http.MethodGet, s.handleStats))
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	response := HealthResponse{
		Status:     "ok",
		Timestamp:  time.Now(),
		CacheValid: !s.dataStore.IsCacheExpired(),
		Uptime:     time.Since(serverStartTime).String(),
	}

	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Access-Control-Allow-Origin", "*")
	json.NewEncoder(w).Encode(response)
}

func (s *Server) handleUsers(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Access-Control-Allow-Origin", "*")

	if r.Method == http.MethodGet {
		users := s.dataStore.GetUsers()
		json.NewEncoder(w).Encode(UsersResponse{Users: users, Count: len(users)})
		return
	}

	if r.Method == http.MethodPost {

		var user User
		if err := json.NewDecoder(r.Body).Decode(&user); err != nil {
			http.Error(w, "Invalid JSON", http.StatusBadRequest)
			return
		}

		if strings.TrimSpace(user.Name) == "" || strings.TrimSpace(user.Email) == "" || strings.TrimSpace(user.Role) == "" {
			http.Error(w, "Missing required fields", http.StatusBadRequest)
			return
		}

		if !emailRegex.MatchString(user.Email) {
			http.Error(w, "Invalid email format", http.StatusBadRequest)
			return
		}

		w.WriteHeader(http.StatusCreated)
		json.NewEncoder(w).Encode(s.dataStore.CreateUser(user))
		return
	}

	http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
}

func (s *Server) handleUserByID(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	// Extract ID from path
	path := strings.TrimPrefix(r.URL.Path, "/api/users/")
	id, err := strconv.Atoi(path)
	if err != nil {
		http.Error(w, "Invalid user ID", http.StatusBadRequest)
		return
	}

	user := s.dataStore.GetUserByID(id)
	if user == nil {
		http.Error(w, "User not found", http.StatusNotFound)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Access-Control-Allow-Origin", "*")
	json.NewEncoder(w).Encode(user)
}

func (s *Server) handleTasks(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Access-Control-Allow-Origin", "*")

	if r.Method == http.MethodGet {
		status := r.URL.Query().Get("status")
		userID := r.URL.Query().Get("userId")
		tasks := s.dataStore.GetTasks(status, userID)
		json.NewEncoder(w).Encode(TasksResponse{Tasks: tasks, Count: len(tasks)})
		return
	}

	if r.Method == http.MethodPost {
		var t Task
		if err := json.NewDecoder(r.Body).Decode(&t); err != nil {
			http.Error(w, "Invalid JSON", http.StatusBadRequest)
			return
		}

		if strings.TrimSpace(t.Title) == "" || strings.TrimSpace(t.Status) == "" || t.UserID == 0 {
			http.Error(w, "All fields (title, status, userId) are required", http.StatusBadRequest)
			return
		}

		if t.Status != "pending" && t.Status != "in-progress" && t.Status != "completed" {
			http.Error(w, "Invalid status. Allowed: pending, in-progress, completed", http.StatusBadRequest)
			return
		}

		if s.dataStore.GetUserByID(t.UserID) == nil {
			http.Error(w, "User with provided userId does not exist", http.StatusBadRequest)
			return
		}

		w.WriteHeader(http.StatusCreated)
		json.NewEncoder(w).Encode(s.dataStore.CreateTask(t))
		return
	}

	http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
}

func (s *Server) handleTaskByID(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Access-Control-Allow-Origin", "*")

	if r.Method != http.MethodPut && r.Method != http.MethodPatch {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	path := strings.TrimPrefix(r.URL.Path, "/api/tasks/")
	id, err := strconv.Atoi(path)
	if err != nil {
		http.Error(w, "Invalid task ID", http.StatusBadRequest)
		return
	}

	var updateData struct {
		Title  *string `json:"title"`
		Status *string `json:"status"`
		UserID *int    `json:"userId"`
	}

	if err := json.NewDecoder(r.Body).Decode(&updateData); err != nil {
		http.Error(w, "Invalid JSON", http.StatusBadRequest)
		return
	}

	if updateData.Status != nil {
		st := *updateData.Status
		if st != "pending" && st != "in-progress" && st != "completed" {
			http.Error(w, "Invalid status. Allowed: pending, in-progress, completed", http.StatusBadRequest)
			return
		}
	}

	if updateData.UserID != nil {
		if s.dataStore.GetUserByID(*updateData.UserID) == nil {
			http.Error(w, "User with provided userId does not exist", http.StatusBadRequest)
			return
		}
	}

	updatedTask := s.dataStore.UpdateTask(id, updateData.Title, updateData.Status, updateData.UserID)
	if updatedTask == nil {
		http.Error(w, "Task not found", http.StatusNotFound)
		return
	}

	json.NewEncoder(w).Encode(updatedTask)
}

func (s *Server) handleStats(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	stats := s.dataStore.GetStats()

	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Access-Control-Allow-Origin", "*")
	json.NewEncoder(w).Encode(stats)
}

func (s *Server) Start(port string) {
	s.setupRoutes()

	if port == "" {
		port = defaultPort
	}

	log.Printf("Go backend server starting on http://localhost:%s", port)
	log.Printf("Serving data directly from Go backend")

	defaultRouter := http.DefaultServeMux
	loggedRouter := requestLogger(defaultRouter)

	if err := http.ListenAndServe(":"+port, loggedRouter); err != nil {
		log.Fatalf("Server failed to start: %v", err)
	}
}
