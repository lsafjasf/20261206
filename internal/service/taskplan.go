package service

import (
	"fmt"
	"time"

	"pendingq/internal/model"
)

// CreateTaskInput 创建任务的入参。
type CreateTaskInput struct {
	ID             string `json:"id"`
	Title          string `json:"title"`
	TimeoutSeconds int    `json:"timeout_seconds"`
}

// PlanQuestionInput 计划中登记的问题。
type PlanQuestionInput struct {
	Key  string   `json:"key"`
	Text string   `json:"text"`
	Tags []string `json:"tags"`
}

// AddPlanInput 登记或修订计划。
type AddPlanInput struct {
	TaskID    string              `json:"task_id"`
	PlanID    string              `json:"plan_id"`
	Title     string              `json:"title"`
	Questions []PlanQuestionInput `json:"questions"`
}

// CreateTask 建立任务聚合，初始版本为 v1。
func (s *Service) CreateTask(in CreateTaskInput) (*model.Task, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if in.ID == "" || in.Title == "" {
		return nil, fmt.Errorf("%w: task id and title are required", ErrInvalidInput)
	}
	if _, exists := s.tasks[in.ID]; exists {
		return nil, fmt.Errorf("%w: task %s already exists", ErrInvalidInput, in.ID)
	}
	timeout := in.TimeoutSeconds
	if timeout <= 0 {
		timeout = DefaultTimeoutSeconds
	}
	now := s.stamp()
	task := &model.Task{
		ID:             in.ID,
		Title:          in.Title,
		Version:        1,
		TimeoutSeconds: timeout,
		CreatedAt:      now,
		UpdatedAt:      now,
	}
	s.tasks[task.ID] = task
	if err := s.flush(); err != nil {
		return nil, err
	}
	return task, nil
}

// AddPlan 登记计划；若任务已有 active 计划，旧计划留存为 superseded，任务版本递增。
func (s *Service) AddPlan(in AddPlanInput) (*model.Plan, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	task, err := s.taskLocked(in.TaskID)
	if err != nil {
		return nil, err
	}
	if in.PlanID == "" || in.Title == "" || len(in.Questions) == 0 {
		return nil, fmt.Errorf("%w: plan id, title and questions are required", ErrInvalidInput)
	}
	for _, p := range s.plans {
		if p.ID == in.PlanID {
			return nil, fmt.Errorf("%w: plan %s already exists", ErrInvalidInput, in.PlanID)
		}
	}
	now := s.stamp()
	if task.ActivePlanID != "" {
		old := s.plans[task.ActivePlanID]
		old.Status = "superseded"
		old.SupersededAt = now
		task.Version++
	}
	plan := &model.Plan{
		ID:          in.PlanID,
		TaskID:      task.ID,
		Version:     task.Version,
		Title:       in.Title,
		Status:      "active",
		QuestionIDs: []string{},
		CreatedAt:   now,
	}
	deadline := s.now().Add(time.Duration(task.TimeoutSeconds) * time.Second).UTC().Format(time.RFC3339Nano)
	for _, qin := range in.Questions {
		if qin.Key == "" || qin.Text == "" {
			return nil, fmt.Errorf("%w: question key and text are required", ErrInvalidInput)
		}
		q := &model.Question{
			ID:        s.id("q"),
			TaskID:    task.ID,
			PlanID:    plan.ID,
			Key:       qin.Key,
			Text:      qin.Text,
			Tags:      qin.Tags,
			Status:    model.StatusPending,
			Version:   task.Version,
			Deadline:  deadline,
			CreatedAt: now,
			UpdatedAt: now,
		}
		s.questions[q.ID] = q
		plan.QuestionIDs = append(plan.QuestionIDs, q.ID)
	}
	s.plans[plan.ID] = plan
	task.ActivePlanID = plan.ID
	task.UpdatedAt = now
	if err := s.flush(); err != nil {
		return nil, err
	}
	return plan, nil
}

// GetTask 返回任务当前状态。
func (s *Service) GetTask(id string) (*model.Task, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.taskLocked(id)
}

// ListPlans 按版本顺序返回任务的全部计划（含已被取代的旧计划）。
func (s *Service) ListPlans(taskID string) ([]model.Plan, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, err := s.taskLocked(taskID); err != nil {
		return nil, err
	}
	out := []model.Plan{}
	for _, p := range s.plans {
		if p.TaskID == taskID {
			out = append(out, *p)
		}
	}
	sortPlans(out)
	return out, nil
}

func sortPlans(plans []model.Plan) {
	for i := 1; i < len(plans); i++ {
		for j := i; j > 0 && plans[j-1].Version > plans[j].Version; j-- {
			plans[j-1], plans[j] = plans[j], plans[j-1]
		}
	}
}

// taskQuestions 返回任务下的全部问题，按创建顺序排列。
func (s *Service) taskQuestions(taskID string) []*model.Question {
	out := []*model.Question{}
	for _, q := range s.questions {
		if q.TaskID == taskID {
			out = append(out, q)
		}
	}
	sortQuestions(out)
	return out
}

func sortQuestions(qs []*model.Question) {
	for i := 1; i < len(qs); i++ {
		for j := i; j > 0 && qs[j-1].ID > qs[j].ID; j-- {
			qs[j-1], qs[j] = qs[j], qs[j-1]
		}
	}
}

func (s *Service) findQuestion(taskID, key string) *model.Question {
	for _, q := range s.questions {
		if q.TaskID == taskID && q.Key == key {
			return q
		}
	}
	return nil
}
