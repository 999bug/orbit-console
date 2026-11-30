package agent

import (
	"context"
	"errors"
	"fmt"
	"log"
	"reflect"
	"strings"
	"sync"
	"time"

	"github.com/robfig/cron/v3"

	"orbit-console/internal/shared"
	_ "time/tzdata"
)

type scheduledTask struct {
	task     shared.ChangeTask
	instance *cron.Cron
}

type Scheduler struct {
	mu      sync.Mutex
	entries map[int64]*scheduledTask
	run     func(shared.ChangeTask)
	runWG   sync.WaitGroup
	closed  bool
}

func NewScheduler(run func(shared.ChangeTask)) *Scheduler {
	return &Scheduler{entries: make(map[int64]*scheduledTask), run: run}
}

// Replace keeps unchanged Cron instances so frequent heartbeats do not postpone
// interval schedules or race fixed wall-clock boundaries.
func (s *Scheduler) Replace(tasks []shared.ChangeTask) error {
	parser := cron.NewParser(cron.Minute | cron.Hour | cron.Dom | cron.Month | cron.Dow | cron.Descriptor)
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return errors.New("scheduler is closed")
	}

	next := make(map[int64]*scheduledTask, len(tasks))
	started := make([]*cron.Cron, 0, len(tasks))
	var scheduleErrors []string
	for _, task := range tasks {
		if !task.Enabled || strings.TrimSpace(task.Cron) == "" {
			continue
		}
		if task.ID <= 0 {
			scheduleErrors = append(scheduleErrors, "enabled task has no id")
			continue
		}
		if _, exists := next[task.ID]; exists {
			scheduleErrors = append(scheduleErrors, fmt.Sprintf("duplicate task id %d", task.ID))
			continue
		}
		if existing := s.entries[task.ID]; existing != nil && reflect.DeepEqual(existing.task, task) {
			next[task.ID] = existing
			continue
		}
		timezone := task.Timezone
		if timezone == "" {
			timezone = "UTC"
		}
		location, err := time.LoadLocation(timezone)
		if err != nil {
			scheduleErrors = append(scheduleErrors, fmt.Sprintf("task %d timezone: %v", task.ID, err))
			continue
		}
		instance := cron.New(cron.WithParser(parser), cron.WithLocation(location))
		taskCopy := task
		_, err = instance.AddFunc(task.Cron, func() {
			s.runWG.Add(1)
			go func() {
				defer s.runWG.Done()
				defer func() {
					if recovered := recover(); recovered != nil {
						log.Printf("scheduled task %d panicked: %v", taskCopy.ID, recovered)
					}
				}()
				if s.run != nil {
					s.run(taskCopy)
				}
			}()
		})
		if err != nil {
			scheduleErrors = append(scheduleErrors, fmt.Sprintf("task %d cron: %v", task.ID, err))
			continue
		}
		next[task.ID] = &scheduledTask{task: taskCopy, instance: instance}
		started = append(started, instance)
	}

	stopped := make([]context.Context, 0, len(s.entries))
	for id, existing := range s.entries {
		if next[id] != existing {
			stopped = append(stopped, existing.instance.Stop())
		}
	}
	s.entries = next
	for _, instance := range started {
		instance.Start()
	}
	for _, stop := range stopped {
		<-stop.Done()
	}
	if len(scheduleErrors) > 0 {
		return errors.New(joinErrors(scheduleErrors))
	}
	return nil
}

func (s *Scheduler) Close() {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return
	}
	s.closed = true
	entries := s.entries
	s.entries = make(map[int64]*scheduledTask)
	stopped := make([]context.Context, 0, len(entries))
	for _, entry := range entries {
		stopped = append(stopped, entry.instance.Stop())
	}
	s.mu.Unlock()
	for _, stop := range stopped {
		<-stop.Done()
	}
	s.runWG.Wait()
}

func joinErrors(messages []string) string {
	result := ""
	for index, message := range messages {
		if index > 0 {
			result += "; "
		}
		result += message
	}
	return result
}
