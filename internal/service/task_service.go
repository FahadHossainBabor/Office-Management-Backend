package service

import (
	"context"
	"errors"
	"time"

	"github.com/industrial-attachment/office-management-backend/internal/model"
	"github.com/industrial-attachment/office-management-backend/internal/repository"
	"gorm.io/gorm"
)

type TaskService struct {
	Repo     *repository.TaskRepository
	UserRepo repository.UserRepository
}

func NewTaskService(repo *repository.TaskRepository, userRepo repository.UserRepository) *TaskService {
	return &TaskService{Repo: repo, UserRepo: userRepo}
}

func (s *TaskService) Create(ctx context.Context, projectID uint, req model.CreateTaskReq) (*model.Task, map[string]string, error) {
	fields := map[string]string{}
	if req.Title == "" {
		fields["title"] = "required"
	}
	if req.AssigneeID == nil || *req.AssigneeID == 0 {
		fields["assignee_id"] = "required"
	}
	// if the provided assignee id is non-zero validate user exists
	if req.AssigneeID != nil && *req.AssigneeID != 0 {
		if _, err := s.UserRepo.GetByID(*req.AssigneeID); err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				fields["assignee_id"] = "user not found"
				return nil, fields, errors.New("validation")
			}
			return nil, nil, err
		}
	}
	if len(fields) > 0 {
		return nil, fields, errors.New("validation")
	}

	var deadline *time.Time
	if req.Deadline != nil && *req.Deadline != "" {
		d, err := time.Parse("2006-01-02", *req.Deadline)
		if err != nil {
			fields["deadline"] = "must be YYYY-MM-DD"
			return nil, fields, errors.New("validation")
		}
		deadline = &d
	}

	t := &model.Task{
		ProjectID:   projectID,
		Title:       req.Title,
		Description: req.Description,
		Deadline:    deadline,
		Status:      model.TaskToDo,
		AssigneeID:  *req.AssigneeID,
	}

	if err := s.Repo.Create(ctx, t); err != nil {
		return nil, nil, err
	}
	return t, nil, nil
}

func (s *TaskService) GetByCompositeID(ctx context.Context, projectID, taskID uint) (*model.Task, error) {
	return s.Repo.GetByCompositeID(ctx, projectID, taskID)
}

// Backwards-compatible: get by global ID
func (s *TaskService) GetByID(ctx context.Context, id uint) (*model.Task, error) {
	return s.Repo.GetByID(ctx, id)
}

func (s *TaskService) Update(ctx context.Context, projectID, taskID uint, req model.UpdateTaskReq) (*model.Task, error) {
	t, err := s.Repo.GetByCompositeID(ctx, projectID, taskID)
	if err != nil {
		return nil, errors.New("task not found")
	}

	if req.Title != "" {
		t.Title = req.Title
	}
	if req.Description != "" {
		t.Description = req.Description
	}
	if req.Deadline != nil && *req.Deadline != "" {
		d, err := time.Parse("2006-01-02", *req.Deadline)
		if err != nil {
			return nil, errors.New("invalid deadline format")
		}
		t.Deadline = &d
	}
	if req.AssigneeID != nil && *req.AssigneeID > 0 {
		// verify assignee exists
		if _, err := s.UserRepo.GetByID(*req.AssigneeID); err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return nil, errors.New("assignee not found")
			}
			return nil, err
		}
		t.AssigneeID = *req.AssigneeID
	}

	if err := s.Repo.Save(ctx, t); err != nil {
		return nil, err
	}
	return t, nil
}

func (s *TaskService) Delete(ctx context.Context, projectID, taskID uint) error {
	_, err := s.Repo.GetByCompositeID(ctx, projectID, taskID)
	if err != nil {
		return errors.New("task not found")
	}
	return s.Repo.Delete(ctx, projectID, taskID)
}

// Delete by global ID
func (s *TaskService) DeleteByID(ctx context.Context, id uint) error {
	_, err := s.Repo.GetByID(ctx, id)
	if err != nil {
		return errors.New("task not found")
	}
	return s.Repo.DeleteByID(ctx, id)
}

func (s *TaskService) ListByProject(ctx context.Context, projectID uint) ([]model.Task, error) {
	return s.Repo.ListByProject(ctx, projectID)
}

func (s *TaskService) UpdateStatus(ctx context.Context, projectID, taskID uint, newStatus model.TaskStatus, canBackward bool) (*model.Task, error) {
	if !isValidStatus(newStatus) {
		return nil, errors.New("invalid_status")
	}

	t, err := s.Repo.GetByCompositeID(ctx, projectID, taskID)
	if err != nil {
		return nil, err
	}

	if !isValidTransition(t.Status, newStatus) {
		return nil, errors.New("invalid_transition")
	}

	backward := (t.Status == model.TaskDone && newStatus == model.TaskInProgress) ||
		(t.Status == model.TaskInProgress && newStatus == model.TaskToDo)

	if backward && !canBackward {
		return nil, errors.New("forbidden_backward")
	}

	now := time.Now().UTC()
	if newStatus == model.TaskInProgress && t.StartedAt == nil {
		t.StartedAt = &now
	}
	if newStatus == model.TaskDone && t.CompletedAt == nil {
		t.CompletedAt = &now
	}

	t.Status = newStatus

	if err := s.Repo.Save(ctx, t); err != nil {
		return nil, err
	}
	return t, nil
}

// UpdateStatus by global ID (for PATCH /tasks/:id/status)
func (s *TaskService) UpdateStatusByID(ctx context.Context, id uint, newStatus model.TaskStatus, canBackward bool) (*model.Task, error) {
	if !isValidStatus(newStatus) {
		return nil, errors.New("invalid_status")
	}

	t, err := s.Repo.GetByID(ctx, id)
	if err != nil {
		return nil, err
	}

	if !isValidTransition(t.Status, newStatus) {
		return nil, errors.New("invalid_transition")
	}

	backward := (t.Status == model.TaskDone && newStatus == model.TaskInProgress) ||
		(t.Status == model.TaskInProgress && newStatus == model.TaskToDo)

	if backward && !canBackward {
		return nil, errors.New("forbidden_backward")
	}

	now := time.Now().UTC()
	if newStatus == model.TaskInProgress && t.StartedAt == nil {
		t.StartedAt = &now
	}
	if newStatus == model.TaskDone && t.CompletedAt == nil {
		t.CompletedAt = &now
	}

	t.Status = newStatus

	if err := s.Repo.Save(ctx, t); err != nil {
		return nil, err
	}
	return t, nil
}

func isValidStatus(s model.TaskStatus) bool {
	return s == model.TaskToDo || s == model.TaskInProgress || s == model.TaskDone
}

func isValidTransition(from, to model.TaskStatus) bool {
	if from == to {
		return true
	}
	switch from {
	case model.TaskToDo:
		return to == model.TaskInProgress
	case model.TaskInProgress:
		return to == model.TaskDone || to == model.TaskToDo
	case model.TaskDone:
		return to == model.TaskInProgress
	default:
		return false
	}
}
