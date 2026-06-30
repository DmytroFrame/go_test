package main

import (
	"encoding/json"
	"log"
	"os"
	"strconv"
	"sync"
	"time"
)

const jsonFilePath = "data.json"

type DataStore struct {
	mu       sync.RWMutex
	users    []User
	tasks    []Task
	cachedAt time.Time
	cacheTTL time.Duration
}

var store = NewDataStore(5 * time.Minute)

func NewDataStore(ttl time.Duration) *DataStore {
	ds := &DataStore{
		cacheTTL: ttl,
	}
	ds.LoadFromFile()
	return ds
}

func (ds *DataStore) LoadFromFile() {
	ds.mu.Lock()
	defer ds.mu.Unlock()

	if _, err := os.Stat(jsonFilePath); os.IsNotExist(err) {
		ds.users = []User{
			{ID: 1, Name: "John Doe", Email: "john@example.com", Role: "developer"},
			{ID: 2, Name: "Jane Smith", Email: "jane@example.com", Role: "designer"},
		}
		ds.tasks = []Task{
			{ID: 1, Title: "Implement authentication", Status: "pending", UserID: 1},
		}
		ds.cachedAt = time.Now()
		ds.saveToFileLocked()
		return
	}

	file, _ := os.ReadFile(jsonFilePath)
	var data struct {
		Users []User `json:"users"`
		Tasks []Task `json:"tasks"`
	}
	if err := json.Unmarshal(file, &data); err == nil {
		ds.users = data.Users
		ds.tasks = data.Tasks
		ds.cachedAt = time.Now()
	}
}

func (ds *DataStore) saveToFileLocked() {
	data := struct {
		Users []User `json:"users"`
		Tasks []Task `json:"tasks"`
	}{Users: ds.users, Tasks: ds.tasks}

	file, err := json.MarshalIndent(data, "", "  ")
	if err != nil {
		log.Printf("Error marshaling JSON: %v", err)
		return
	}
	_ = os.WriteFile(jsonFilePath, file, 0644)
	ds.cachedAt = time.Now()
}

func (ds *DataStore) IsCacheExpired() bool {
	ds.mu.RLock()
	defer ds.mu.RUnlock()
	return time.Since(ds.cachedAt) > ds.cacheTTL
}

func (ds *DataStore) GetUsers() []User {
	ds.mu.RLock()
	defer ds.mu.RUnlock()
	return ds.users
}

func (ds *DataStore) GetUserByID(id int) *User {
	ds.mu.RLock()
	defer ds.mu.RUnlock()
	for i := range ds.users {
		if ds.users[i].ID == id {
			return &ds.users[i]
		}
	}
	return nil
}

func (ds *DataStore) CreateUser(user User) *User {
	ds.mu.Lock()
	defer ds.mu.Unlock()

	if len(ds.users) > 0 {
		user.ID = ds.users[len(ds.users)-1].ID + 1
	} else {
		user.ID = 1
	}

	ds.users = append(ds.users, user)
	ds.saveToFileLocked()
	return &user
}

func (ds *DataStore) GetTasks(status, userID string) []Task {
	ds.mu.RLock()
	defer ds.mu.RUnlock()

	var filtered []Task
	for _, task := range ds.tasks {
		matchStatus := status == "" || task.Status == status
		matchUserID := true
		if userID != "" {
			if id, err := strconv.Atoi(userID); err == nil {
				matchUserID = task.UserID == id
			} else {
				matchUserID = false
			}
		}
		if matchStatus && matchUserID {
			filtered = append(filtered, task)
		}
	}
	return filtered
}

func (ds *DataStore) CreateTask(task Task) *Task {
	ds.mu.Lock()
	defer ds.mu.Unlock()

	if len(ds.tasks) > 0 {
		task.ID = ds.tasks[len(ds.tasks)-1].ID + 1
	} else {
		task.ID = 1
	}

	ds.tasks = append(ds.tasks, task)
	ds.saveToFileLocked()
	return &task
}

func (ds *DataStore) UpdateTask(id int, title *string, status *string, userID *int) *Task {
	ds.mu.Lock()
	defer ds.mu.Unlock()

	for i := range ds.tasks {
		if ds.tasks[i].ID == id {
			if title != nil {
				ds.tasks[i].Title = *title
			}
			if status != nil {
				ds.tasks[i].Status = *status
			}
			if userID != nil {
				ds.tasks[i].UserID = *userID
			}
			ds.saveToFileLocked()
			return &ds.tasks[i]
		}
	}
	return nil
}

func (ds *DataStore) GetStats() StatsResponse {
	ds.mu.RLock()
	defer ds.mu.RUnlock()

	var stats StatsResponse
	stats.Users.Total = len(ds.users)
	stats.Tasks.Total = len(ds.tasks)
	for _, task := range ds.tasks {
		switch task.Status {
		case "pending":
			stats.Tasks.Pending++
		case "in-progress":
			stats.Tasks.InProgress++
		case "completed":
			stats.Tasks.Completed++
		}
	}
	return stats
}
