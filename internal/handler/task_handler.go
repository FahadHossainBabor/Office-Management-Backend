package handler

import (
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"
	"github.com/industrial-attachment/office-management-backend/internal/model"
	"github.com/industrial-attachment/office-management-backend/internal/service"
)

type TaskHandler struct {
	Service *service.TaskService
}

func NewTaskHandler(svc *service.TaskService) *TaskHandler {
	return &TaskHandler{Service: svc}
}

// CreateTask creates a new task
// POST /api/v1/projects/:project_id/tasks
// Admins can assign to any user; normal users are assigned to themselves
func (h *TaskHandler) CreateTask(c *gin.Context) {
	projectID64, err := strconv.ParseUint(c.Param("project_id"), 10, 64)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid project id"})
		return
	}

	// Get current user from context
	currentUserID, exists := c.Get("userID")
	if !exists {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "user not authenticated"})
		return
	}
	curUserID := currentUserID.(uint)

	// Get user role
	userRole, _ := c.Get("role")
	role := userRole.(string)

	var req model.CreateTaskReq
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid body"})
		return
	}

	// Role-based assignee handling:
	// - Admin/super_admin can assign to anyone (use provided assignee_id or default to self)
	// - Normal users always assign to themselves
	isAdmin := role == "admin" || role == "super_admin"

	if isAdmin {
		// Admin: use provided assignee_id, or default to self
		if req.AssigneeID == nil {
			req.AssigneeID = &curUserID
		}
	} else {
		// Normal user: always assign to self, ignore any provided assignee_id
		req.AssigneeID = &curUserID
	}

	task, fields, err := h.Service.Create(c.Request.Context(), uint(projectID64), req)
	if err != nil {
		if err.Error() == "validation" {
			c.JSON(http.StatusBadRequest, gin.H{"error": "validation failed", "fields": fields})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": "server error"})
		return
	}

	c.JSON(http.StatusCreated, task)
}

// GetTask retrieves a single task by ID
// GET /api/v1/tasks/:id
func (h *TaskHandler) GetTask(c *gin.Context) {
	projectID64, err := strconv.ParseUint(c.Param("project_id"), 10, 64)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid project id"})
		return
	}
	taskID64, err := strconv.ParseUint(c.Param("task_id"), 10, 64)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid task id"})
		return
	}

	task, err := h.Service.GetByCompositeID(c.Request.Context(), uint(projectID64), uint(taskID64))
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "task not found"})
		return
	}

	c.JSON(http.StatusOK, task)
}

// ListTasksByProject lists all tasks in a project
// GET /api/v1/projects/:project_id/tasks
func (h *TaskHandler) ListTasksByProject(c *gin.Context) {
	projectID64, err := strconv.ParseUint(c.Param("project_id"), 10, 64)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid project id"})
		return
	}

	tasks, err := h.Service.ListByProject(c.Request.Context(), uint(projectID64))
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "server error"})
		return
	}

	c.JSON(http.StatusOK, tasks)
}

// UpdateTask updates task title, description, deadline, and assignee
// PUT /api/v1/projects/:project_id/tasks/:task_id
// Only the task assignee (owner) can update their own task
func (h *TaskHandler) UpdateTask(c *gin.Context) {
	projectID64, err := strconv.ParseUint(c.Param("project_id"), 10, 64)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid project id"})
		return
	}
	taskID64, err := strconv.ParseUint(c.Param("task_id"), 10, 64)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid task id"})
		return
	}

	var req model.UpdateTaskReq
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid body"})
		return
	}

	// Get current user from context
	currentUserID, exists := c.Get("userID")
	if !exists {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "user not authenticated"})
		return
	}
	curUserID := currentUserID.(uint)

	// Check task ownership: only assignee or admin can update
	task, err := h.Service.GetByCompositeID(c.Request.Context(), uint(projectID64), uint(taskID64))
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "task not found"})
		return
	}
	userRole, _ := c.Get("role")
	role := userRole.(string)
	isAdmin := role == "admin" || role == "super_admin"
	if !isAdmin && task.AssigneeID != curUserID {
		c.JSON(http.StatusForbidden, gin.H{"error": "you can only update your own tasks"})
		return
	}

	updated, err := h.Service.Update(c.Request.Context(), uint(projectID64), uint(taskID64), req)
	if err != nil {
		switch err.Error() {
		case "task not found":
			c.JSON(http.StatusNotFound, gin.H{"error": "task not found"})
		default:
			c.JSON(http.StatusInternalServerError, gin.H{"error": "server error"})
		}
		return
	}

	c.JSON(http.StatusOK, updated)
}

// DeleteTask deletes a task
// DELETE /api/v1/projects/:project_id/tasks/:task_id
// Only the task assignee (owner) can delete their own task
func (h *TaskHandler) DeleteTask(c *gin.Context) {
	projectID64, err := strconv.ParseUint(c.Param("project_id"), 10, 64)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid project id"})
		return
	}
	taskID64, err := strconv.ParseUint(c.Param("task_id"), 10, 64)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid task id"})
		return
	}

	// Get current user from context
	currentUserID, exists := c.Get("userID")
	if !exists {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "user not authenticated"})
		return
	}
	curUserID := currentUserID.(uint)

	// Check task ownership: only assignee or admin can delete
	task, err := h.Service.GetByCompositeID(c.Request.Context(), uint(projectID64), uint(taskID64))
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "task not found"})
		return
	}
	userRole, _ := c.Get("role")
	role := userRole.(string)
	isAdmin := role == "admin" || role == "super_admin"
	if !isAdmin && task.AssigneeID != curUserID {
		c.JSON(http.StatusForbidden, gin.H{"error": "you can only delete your own tasks"})
		return
	}

	err = h.Service.Delete(c.Request.Context(), uint(projectID64), uint(taskID64))
	if err != nil {
		switch err.Error() {
		case "task not found":
			c.JSON(http.StatusNotFound, gin.H{"error": "task not found"})
		default:
			c.JSON(http.StatusInternalServerError, gin.H{"error": "server error"})
		}
		return
	}

	c.JSON(http.StatusOK, gin.H{"message": "task deleted successfully"})
}

// UpdateTaskStatus updates task status
// PUT /api/v1/projects/:project_id/tasks/:task_id/status or /api/v1/tasks/:id/status
// Only the task assignee (owner) can update task status
func (h *TaskHandler) UpdateTaskStatus(c *gin.Context) {
	// Support two styles:
	// 1) project-scoped: /projects/:project_id/tasks/:task_id/status
	// 2) global id: /tasks/:id/status

	// Get current user from context
	currentUserID, exists := c.Get("userID")
	if !exists {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "user not authenticated"})
		return
	}
	curUserID := currentUserID.(uint)

	var (
		useGlobalID bool
		globalID    uint64
		projectID64 uint64
		taskID64    uint64
	)

	if id := c.Param("id"); id != "" {
		// route: /tasks/:id/status
		gid, err := strconv.ParseUint(id, 10, 64)
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "invalid task id"})
			return
		}
		useGlobalID = true
		globalID = gid
	} else {
		// route: /projects/:project_id/tasks/:task_id/status
		pid, err := strconv.ParseUint(c.Param("project_id"), 10, 64)
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "invalid project id"})
			return
		}
		tid, err := strconv.ParseUint(c.Param("task_id"), 10, 64)
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "invalid task id"})
			return
		}
		projectID64 = pid
		taskID64 = tid
	}

	var req model.UpdateTaskStatusReq
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid body"})
		return
	}

	// Check task ownership: only assignee or admin can update status
	var task *model.Task
	var err error
	if useGlobalID {
		task, err = h.Service.GetByID(c.Request.Context(), uint(globalID))
	} else {
		task, err = h.Service.GetByCompositeID(c.Request.Context(), uint(projectID64), uint(taskID64))
	}
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "task not found"})
		return
	}
	userRole, _ := c.Get("role")
	role := userRole.(string)
	isAdmin := role == "admin" || role == "super_admin"
	if !isAdmin && task.AssigneeID != curUserID {
		c.JSON(http.StatusForbidden, gin.H{"error": "you can only update status for your own tasks"})
		return
	}

	// later: take from role/permission middleware
	canBackward := false

	var updated *model.Task
	if useGlobalID {
		updated, err = h.Service.UpdateStatusByID(c.Request.Context(), uint(globalID), req.Status, canBackward)
	} else {
		updated, err = h.Service.UpdateStatus(c.Request.Context(), uint(projectID64), uint(taskID64), req.Status, canBackward)
	}
	if err != nil {
		switch err.Error() {
		case "invalid_status":
			c.JSON(http.StatusBadRequest, gin.H{"error": "invalid status"})
		case "invalid_transition":
			c.JSON(http.StatusConflict, gin.H{"error": "invalid transition"})
		case "forbidden_backward":
			c.JSON(http.StatusForbidden, gin.H{"error": "not allowed"})
		default:
			c.JSON(http.StatusInternalServerError, gin.H{"error": "server error"})
		}
		return
	}

	c.JSON(http.StatusOK, updated)
}
