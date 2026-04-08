package worker

import (
	"context"
	"log/slog"
	"sync"
)

// Job represents a unit of work for ingestion.
type Job struct {
	Path       string
	Queue      string
	Priority   int
	Refresh    bool
	RetryCount int
}

// Result carries the outcome of processing a single job.
type Result struct {
	Job   Job
	Error error
}

// ProcessFunc is the function signature the pool calls per job.
type ProcessFunc func(ctx context.Context, job Job) error

// Pool is a bounded goroutine worker pool.
type Pool struct {
	size    int
	process ProcessFunc
	logger  *slog.Logger
}

// New creates a worker pool.
func New(size int, fn ProcessFunc, logger *slog.Logger) *Pool {
	if size < 1 {
		size = 1
	}
	return &Pool{
		size:    size,
		process: fn,
		logger:  logger,
	}
}

// Run starts the pool, consuming jobs from the input channel.
// It blocks until all in-flight work finishes after ctx cancellation or
// the jobs channel is closed. Results are sent to the returned channel.
func (p *Pool) Run(ctx context.Context, jobs <-chan Job) <-chan Result {
	results := make(chan Result, p.size)
	var wg sync.WaitGroup

	for i := 0; i < p.size; i++ {
		wg.Add(1)
		go func(workerID int) {
			defer wg.Done()
			p.worker(ctx, workerID, jobs, results)
		}(i)
	}

	go func() {
		wg.Wait()
		close(results)
	}()

	return results
}

func (p *Pool) worker(ctx context.Context, id int, jobs <-chan Job, results chan<- Result) {
	logger := p.logger.With("worker_id", id)
	logger.Info("worker started")

	defer func() {
		if r := recover(); r != nil {
			logger.Error("worker panic recovered", "panic", r)
		}
	}()

	for {
		select {
		case <-ctx.Done():
			logger.Info("worker stopping", "reason", "context_cancelled")
			return
		case job, ok := <-jobs:
			if !ok {
				logger.Info("worker stopping", "reason", "channel_closed")
				return
			}
			logger.Info("processing file", "path", job.Path, "queue", job.Queue, "priority", job.Priority)
			err := p.process(ctx, job)
			if err != nil {
				logger.Error("processing failed", "path", job.Path, "queue", job.Queue, "error", err)
			} else {
				logger.Info("processing completed", "path", job.Path, "queue", job.Queue)
			}
			select {
			case results <- Result{
				Job:   job,
				Error: err,
			}:
			case <-ctx.Done():
				logger.Info("worker stopping", "reason", "context_cancelled_during_result_send")
				return
			}
		}
	}
}
