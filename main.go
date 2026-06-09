package main

import (
	"fmt"
	"html/template"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

type TaskList string
type Priority string

const (
	Inbox    TaskList = "INBOX"
	Work     TaskList = "WORK"
	Personal TaskList = "PERSONAL"
	Design   TaskList = "DESIGN"
	Learning TaskList = "LEARNING"
)

const (
	High   Priority = "HIGH"
	Medium Priority = "MEDIUM"
	Low    Priority = "LOW"
)

type Task struct {
	ID          uint       `gorm:"primaryKey;autoIncrement"`
	Title       string     `gorm:"not null"`
	Description string
	TaskList    TaskList   `gorm:"default:'INBOX'"`
	Priority    Priority   `gorm:"default:'MEDIUM'"`
	DueDate     *time.Time
	Completed   bool       `gorm:"default:false"`
	CreatedAt   time.Time
}

func (t Task) ListColor() string {
	switch t.TaskList {
	case Inbox:    return "#8b8bf5"
	case Work:     return "#f59e0b"
	case Personal: return "#10b981"
	case Design:   return "#f43f5e"
	case Learning: return "#3b82f6"
	}
	return "#8b8bf5"
}

func (t Task) ListLabel() string {
	switch t.TaskList {
	case Inbox:    return "Inbox"
	case Work:     return "Work"
	case Personal: return "Personal"
	case Design:   return "Design"
	case Learning: return "Learning"
	}
	return "Inbox"
}

func (t Task) PriorityColor() string {
	switch t.Priority {
	case High:   return "#f43f5e"
	case Medium: return "#f59e0b"
	case Low:    return "#10b981"
	}
	return "#f59e0b"
}

func (t Task) IsOverdue() bool {
	return t.DueDate != nil && !t.Completed && t.DueDate.Before(time.Now())
}

func (t Task) DaysOverdue() int {
	if !t.IsOverdue() { return 0 }
	return int(time.Since(*t.DueDate).Hours() / 24)
}

func (t Task) FormatDueDate() string {
	if t.DueDate == nil { return "" }
	return t.DueDate.Format("Jan 2")
}

var db *gorm.DB

func initDB() {
	var err error
	db, err = gorm.Open(sqlite.Open("todo.db"), &gorm.Config{})
	if err != nil { panic("failed to connect to database") }
	db.AutoMigrate(&Task{})
	seedData()
}

func seedData() {
	var count int64
	db.Model(&Task{}).Count(&count)
	if count > 0 { return }
	now := time.Now()
	tasks := []Task{
		{Title: "Read documentation", Description: "Read Go and HTMX docs", TaskList: Inbox, Priority: Low},
		{Title: "Sketch the onboarding flow", Description: "Design wireframes", TaskList: Design, Priority: High, DueDate: timePtr(now.AddDate(0, 0, -2))},
		{Title: "Review pull requests", Description: "Review open PRs", TaskList: Work, Priority: High, DueDate: timePtr(now.AddDate(0, 0, -3))},
		{Title: "Reply to the design team", Description: "Answer questions", TaskList: Work, Priority: Medium},
		{Title: "Buy oat milk + coffee beans", Description: "Supermarket run", TaskList: Personal, Priority: Low, DueDate: timePtr(now.AddDate(0, 0, -4))},
	}
	db.Create(&tasks)
}

func timePtr(t time.Time) *time.Time { return &t }

func detectCategory(title, explicit string) TaskList {
	if explicit != "" && explicit != "AUTO" {
		return TaskList(explicit)
	}
	l := strings.ToLower(title)
	for _, kw := range []string{"design", "sketch", "figma", "ui", "ux", "wireframe", "mockup"} {
		if strings.Contains(l, kw) { return Design }
	}
	for _, kw := range []string{"work", "meeting", "email", "report", "review", "pull", "deploy", "code", "bug", "feature"} {
		if strings.Contains(l, kw) { return Work }
	}
	for _, kw := range []string{"learn", "study", "course", "book", "read", "tutorial"} {
		if strings.Contains(l, kw) { return Learning }
	}
	for _, kw := range []string{"buy", "grocery", "gym", "doctor", "home", "family", "dinner", "cook", "clean"} {
		if strings.Contains(l, kw) { return Personal }
	}
	return Inbox
}

type Stats struct {
	Total         int64
	Active        int64
	Completed     int64
	TodayDone     int64
	Progress      int
	CountByList   map[TaskList]int64
	CountHigh     int64
	CountMedium   int64
	CurrentStatus string
	CurrentList   string
}

func getStats(status, list string) Stats {
	var total, active, completed, todayDone int64
	db.Model(&Task{}).Count(&total)
	db.Model(&Task{}).Where("completed = ?", false).Count(&active)
	db.Model(&Task{}).Where("completed = ?", true).Count(&completed)
	today := time.Now().Format("2006-01-02")
	db.Model(&Task{}).Where("completed = ? AND DATE(created_at) = ?", true, today).Count(&todayDone)

	progress := 0
	if total > 0 {
		progress = int(math.Round(float64(completed) / float64(total) * 100))
	}

	countByList := map[TaskList]int64{}
	for _, tl := range []TaskList{Inbox, Work, Personal, Design, Learning} {
		var c int64
		db.Model(&Task{}).Where("task_list = ?", tl).Count(&c)
		countByList[tl] = c
	}

	var countHigh, countMedium int64
	db.Model(&Task{}).Where("completed = ? AND priority = ?", false, High).Count(&countHigh)
	db.Model(&Task{}).Where("completed = ? AND priority = ?", false, Medium).Count(&countMedium)

	return Stats{
		Total: total, Active: active, Completed: completed,
		TodayDone: todayDone, Progress: progress,
		CountByList: countByList, CountHigh: countHigh, CountMedium: countMedium,
		CurrentStatus: status, CurrentList: list,
	}
}

func getTasks(status, list string) []Task {
	var tasks []Task
	q := db.Order("created_at desc")
	if list != "" {
		q = q.Where("task_list = ?", strings.ToUpper(list))
	} else {
		switch strings.ToUpper(status) {
		case "ACTIVE":    q = q.Where("completed = ?", false)
		case "COMPLETED": q = q.Where("completed = ?", true)
		}
	}
	q.Find(&tasks)
	return tasks
}

type PageData struct {
	Tasks     []Task
	Stats     Stats
	TaskLists []TaskList
}

var taskLists = []TaskList{Inbox, Work, Personal, Design, Learning}

func buildPageData(status, list string) PageData {
	return PageData{
		Tasks:     getTasks(status, list),
		Stats:     getStats(status, list),
		TaskLists: taskLists,
	}
}

var tmpl *template.Template

func loadTemplates() {
	funcMap := template.FuncMap{
		"listColor": func(tl TaskList) string {
			switch tl {
			case Inbox:    return "#8b8bf5"
			case Work:     return "#f59e0b"
			case Personal: return "#10b981"
			case Design:   return "#f43f5e"
			case Learning: return "#3b82f6"
			}
			return "#8b8bf5"
		},
		"listLabel": func(tl TaskList) string {
			switch tl {
			case Inbox:    return "Inbox"
			case Work:     return "Work"
			case Personal: return "Personal"
			case Design:   return "Design"
			case Learning: return "Learning"
			}
			return "Inbox"
		},
		"mul":     func(a, b float64) float64 { return a * b },
		"sub":     func(a, b float64) float64 { return a - b },
		"float64": func(i int) float64 { return float64(i) },
		"toString": func(v interface{}) string { return fmt.Sprintf("%v", v) },
	}
	tmpl = template.Must(template.New("").Funcs(funcMap).ParseGlob("templates/*.html"))
	tmpl = template.Must(tmpl.ParseGlob("templates/fragments/*.html"))
}

func handleIndex(c *gin.Context) {
	status := c.DefaultQuery("status", "ALL")
	list := c.Query("list")
	data := buildPageData(status, list)
	c.Header("Content-Type", "text/html")
	tmpl.ExecuteTemplate(c.Writer, "index.html", data)
}

func handleGetTasks(c *gin.Context) {
	status := c.DefaultQuery("status", "ALL")
	list := c.Query("list")
	data := buildPageData(status, list)
	c.Header("Content-Type", "text/html")
	tmpl.ExecuteTemplate(c.Writer, "task-list-content", data)
}

func handleAddTask(c *gin.Context) {
	title := c.PostForm("title")
	description := c.PostForm("description")
	taskListStr := c.DefaultPostForm("taskList", "AUTO")
	priorityStr := c.DefaultPostForm("priority", "MEDIUM")
	dueDateStr := c.PostForm("dueDate")
	currentStatus := c.DefaultPostForm("currentStatus", "ALL")
	currentList := c.PostForm("currentList")

	task := Task{
		Title:       title,
		Description: description,
		TaskList:    detectCategory(title, taskListStr),
		Priority:    Priority(strings.ToUpper(priorityStr)),
		CreatedAt:   time.Now(),
	}
	if dueDateStr != "" {
		t, err := time.Parse("2006-01-02", dueDateStr)
		if err == nil { task.DueDate = &t }
	}
	db.Create(&task)

	data := buildPageData(currentStatus, currentList)
	c.Header("Content-Type", "text/html")
	tmpl.ExecuteTemplate(c.Writer, "task-list-content", data)
}

func handleToggle(c *gin.Context) {
	id, _ := strconv.Atoi(c.Param("id"))
	var task Task
	db.First(&task, id)
	task.Completed = !task.Completed
	db.Save(&task)
	status := c.DefaultQuery("status", "ALL")
	list := c.Query("list")
	data := buildPageData(status, list)
	c.Header("Content-Type", "text/html")
	tmpl.ExecuteTemplate(c.Writer, "task-list-content", data)
}

func handleDelete(c *gin.Context) {
	id, _ := strconv.Atoi(c.Param("id"))
	db.Delete(&Task{}, id)
	status := c.DefaultQuery("status", "ALL")
	list := c.Query("list")
	data := buildPageData(status, list)
	c.Header("Content-Type", "text/html")
	tmpl.ExecuteTemplate(c.Writer, "task-list-content", data)
}

func handleClearCompleted(c *gin.Context) {
	db.Where("completed = ?", true).Delete(&Task{})
	status := c.DefaultQuery("status", "ALL")
	list := c.Query("list")
	data := buildPageData(status, list)
	c.Header("Content-Type", "text/html")
	tmpl.ExecuteTemplate(c.Writer, "task-list-content", data)
}

func handleStats(c *gin.Context) {
	status := c.DefaultQuery("status", "ALL")
	list := c.Query("list")
	data := buildPageData(status, list)
	c.Header("Content-Type", "text/html")
	tmpl.ExecuteTemplate(c.Writer, "stats-content", data)
}

func main() {
	initDB()
	loadTemplates()

	r := gin.Default()
	r.GET("/", handleIndex)
	r.GET("/tasks", handleGetTasks)
	r.POST("/tasks", handleAddTask)
	r.PATCH("/tasks/:id/toggle", handleToggle)
	r.DELETE("/tasks/:id", handleDelete)
	r.DELETE("/tasks/completed", handleClearCompleted)
	r.GET("/stats", handleStats)

	r.Run(":8080")
}

var _ = http.StatusOK