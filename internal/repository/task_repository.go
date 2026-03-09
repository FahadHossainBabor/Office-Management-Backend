package repository

import (
	"context"

	"github.com/industrial-attachment/office-management-backend/internal/model"
	"gorm.io/gorm"
)

type TaskRepository struct {
	DB *gorm.DB
}

func NewTaskRepository(db *gorm.DB) *TaskRepository {
	return &TaskRepository{DB: db}
}

func (r *TaskRepository) Create(ctx context.Context, t *model.Task) error {
	// assign next task_id within the project
	var maxID int64
	r.DB.WithContext(ctx).Model(&model.Task{}).
		Where("project_id = ?", t.ProjectID).
		Select("COALESCE(MAX(task_id),0)").
		Scan(&maxID)
	t.TaskID = uint(maxID) + 1
	return r.DB.WithContext(ctx).Create(t).Error
}

func (r *TaskRepository) GetByCompositeID(ctx context.Context, projectID, taskID uint) (*model.Task, error) {
	var t model.Task
	if err := r.DB.WithContext(ctx).
		Where("project_id = ? AND task_id = ?", projectID, taskID).
		First(&t).Error; err != nil {
		return nil, err
	}
	return &t, nil
}

func (r *TaskRepository) GetByID(ctx context.Context, id uint) (*model.Task, error) {
	var t model.Task
	if err := r.DB.WithContext(ctx).First(&t, id).Error; err != nil {
		return nil, err
	}
	return &t, nil
}

func (r *TaskRepository) Delete(ctx context.Context, projectID, taskID uint) error {
	return r.DB.WithContext(ctx).
		Where("project_id = ? AND task_id = ?", projectID, taskID).
		Delete(&model.Task{}).Error
}

func (r *TaskRepository) DeleteByID(ctx context.Context, id uint) error {
	return r.DB.WithContext(ctx).Delete(&model.Task{}, id).Error
}

func (r *TaskRepository) ListByProject(ctx context.Context, projectID uint) ([]model.Task, error) {
	var tasks []model.Task
	err := r.DB.WithContext(ctx).
		Where("project_id = ?", projectID).
		Order("task_id DESC").
		Find(&tasks).Error
	return tasks, err
}

func (r *TaskRepository) Save(ctx context.Context, t *model.Task) error {
	return r.DB.WithContext(ctx).Save(t).Error
}
