package dispatch

import (
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"
)

var (
	ErrNotFound        = errors.New("not found")
	ErrConflict        = errors.New("conflict")
	ErrInvalidArgument = errors.New("invalid argument")
	ErrNoCandidate     = errors.New("no eligible candidate")
)

type Service struct {
	mu        sync.Mutex
	now       func() time.Time
	reviewers map[string]*Reviewer
	tasks     map[string]*Task
	workloads map[string]*WorkloadRecord
	archive   *Archive
	nextAudit int
}

func NewService(seed Seed, archive *Archive) (*Service, error) {
	if archive == nil {
		return nil, errors.New("archive is required")
	}
	service := &Service{
		now:       time.Now,
		reviewers: make(map[string]*Reviewer, len(seed.Reviewers)),
		tasks:     make(map[string]*Task, len(seed.Tasks)),
		workloads: make(map[string]*WorkloadRecord, len(seed.Workloads)),
		archive:   archive,
		nextAudit: archive.Count(),
	}
	now := service.now().UTC()
	for _, item := range seed.Reviewers {
		reviewer, err := normalizeReviewer(item, now)
		if err != nil {
			return nil, err
		}
		if _, exists := service.reviewers[reviewer.ID]; exists {
			return nil, fmt.Errorf("duplicate reviewer id %q", reviewer.ID)
		}
		service.reviewers[reviewer.ID] = &reviewer
	}
	for _, item := range seed.Tasks {
		task, err := normalizeTask(item, now)
		if err != nil {
			return nil, err
		}
		if _, exists := service.tasks[task.ID]; exists {
			return nil, fmt.Errorf("duplicate task id %q", task.ID)
		}
		if task.AssigneeID != "" {
			if _, exists := service.reviewers[task.AssigneeID]; !exists {
				return nil, fmt.Errorf("task %q references unknown reviewer %q", task.ID, task.AssigneeID)
			}
		}
		service.tasks[task.ID] = &task
	}
	for _, item := range seed.Workloads {
		record, err := normalizeWorkload(item, now)
		if err != nil {
			return nil, err
		}
		if _, exists := service.reviewers[record.ReviewerID]; !exists {
			return nil, fmt.Errorf("workload %q references unknown reviewer %q", record.ID, record.ReviewerID)
		}
		if _, exists := service.workloads[record.ReviewerID]; exists {
			return nil, fmt.Errorf("duplicate workload for reviewer %q", record.ReviewerID)
		}
		service.workloads[record.ReviewerID] = &record
	}
	return service, nil
}

func normalizeReviewer(item Reviewer, now time.Time) (Reviewer, error) {
	item.ID = strings.TrimSpace(item.ID)
	item.Name = strings.TrimSpace(item.Name)
	if item.ID == "" || item.Name == "" {
		return Reviewer{}, errors.New("reviewer id and name are required")
	}
	if item.Capacity <= 0 {
		return Reviewer{}, fmt.Errorf("reviewer %q capacity must be positive", item.ID)
	}
	if !item.MaxRisk.Valid() {
		return Reviewer{}, fmt.Errorf("reviewer %q has invalid max risk %q", item.ID, item.MaxRisk)
	}
	if item.State == "" {
		item.State = ReviewerActive
	}
	if !item.State.Valid() {
		return Reviewer{}, fmt.Errorf("reviewer %q has invalid state %q", item.ID, item.State)
	}
	if item.UpdatedAt.IsZero() {
		item.UpdatedAt = now
	}
	item.Specialties = append([]string(nil), item.Specialties...)
	return item, nil
}

func normalizeTask(item Task, now time.Time) (Task, error) {
	item.ID = strings.TrimSpace(item.ID)
	if item.ID == "" {
		return Task{}, errors.New("task id is required")
	}
	if !item.Risk.Valid() {
		return Task{}, fmt.Errorf("task %q has invalid risk %q", item.ID, item.Risk)
	}
	if item.State == "" {
		item.State = TaskPending
	}
	if !item.State.Valid() {
		return Task{}, fmt.Errorf("task %q has invalid state %q", item.ID, item.State)
	}
	if item.Version == 0 {
		item.Version = 1
	}
	if item.CreatedAt.IsZero() {
		item.CreatedAt = now
	}
	if item.UpdatedAt.IsZero() {
		item.UpdatedAt = item.CreatedAt
	}
	item.RequiredSpecialties = append([]string(nil), item.RequiredSpecialties...)
	if item.State == TaskInReview && item.AssigneeID == "" {
		return Task{}, fmt.Errorf("in-review task %q has no assignee", item.ID)
	}
	if item.State != TaskInReview {
		item.AssigneeID = ""
	}
	return item, nil
}

func normalizeWorkload(item WorkloadRecord, now time.Time) (WorkloadRecord, error) {
	item.ID = strings.TrimSpace(item.ID)
	item.ReviewerID = strings.TrimSpace(item.ReviewerID)
	item.Source = strings.TrimSpace(item.Source)
	item.ProcessingStatus = strings.TrimSpace(item.ProcessingStatus)
	item.State = strings.TrimSpace(item.State)
	if item.ID == "" || item.ReviewerID == "" {
		return WorkloadRecord{}, errors.New("workload id and reviewerId are required")
	}
	if item.Source == "" || item.ProcessingStatus == "" || item.State == "" {
		return WorkloadRecord{}, fmt.Errorf("workload %q must preserve source, processingStatus and state", item.ID)
	}
	if item.Capacity <= 0 {
		return WorkloadRecord{}, fmt.Errorf("workload %q capacity must be positive", item.ID)
	}
	if item.ObservedAt.IsZero() {
		item.ObservedAt = now
	}
	return item, nil
}

func (s *Service) Reviewers() []Reviewer {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.reviewersLocked()
}

func (s *Service) Tasks() []Task {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.tasksLocked()
}

func (s *Service) Workloads() []WorkloadRecord {
	s.mu.Lock()
	defer s.mu.Unlock()
	result := make([]WorkloadRecord, 0, len(s.workloads))
	for _, record := range s.workloads {
		clone := *record
		result = append(result, clone)
	}
	sort.Slice(result, func(i, j int) bool { return result[i].ReviewerID < result[j].ReviewerID })
	return result
}

func (s *Service) Archive() *Archive {
	return s.archive
}

func (s *Service) reviewersLocked() []Reviewer {
	result := make([]Reviewer, 0, len(s.reviewers))
	for _, reviewer := range s.reviewers {
		result = append(result, cloneReviewer(*reviewer))
	}
	sort.Slice(result, func(i, j int) bool { return result[i].ID < result[j].ID })
	return result
}

func (s *Service) tasksLocked() []Task {
	result := make([]Task, 0, len(s.tasks))
	for _, task := range s.tasks {
		result = append(result, cloneTask(*task))
	}
	sort.Slice(result, func(i, j int) bool {
		if result[i].CreatedAt.Equal(result[j].CreatedAt) {
			return result[i].ID < result[j].ID
		}
		return result[i].CreatedAt.Before(result[j].CreatedAt)
	})
	return result
}

func cloneReviewer(reviewer Reviewer) Reviewer {
	reviewer.Specialties = append([]string(nil), reviewer.Specialties...)
	return reviewer
}

func cloneTask(task Task) Task {
	task.RequiredSpecialties = append([]string(nil), task.RequiredSpecialties...)
	return task
}

func cloneTasks(source map[string]*Task) map[string]*Task {
	result := make(map[string]*Task, len(source))
	for id, task := range source {
		clone := cloneTask(*task)
		result[id] = &clone
	}
	return result
}

func cloneReviewers(source map[string]*Reviewer) map[string]*Reviewer {
	result := make(map[string]*Reviewer, len(source))
	for id, reviewer := range source {
		clone := cloneReviewer(*reviewer)
		result[id] = &clone
	}
	return result
}

func cloneWorkloads(source map[string]*WorkloadRecord) map[string]*WorkloadRecord {
	result := make(map[string]*WorkloadRecord, len(source))
	for id, record := range source {
		clone := *record
		result[id] = &clone
	}
	return result
}
