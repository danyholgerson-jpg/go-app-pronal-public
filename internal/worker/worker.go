package worker

import (
	"context"
	"log/slog"
	"sync"
	"time"
)

// HandlerFunc processes a dequeued job.
type HandlerFunc func(context.Context, *Job) error

// Worker manages a pool of goroutines that dequeue and process jobs.
type Worker struct {
	queue    *Queue
	handlers map[string]HandlerFunc
	cancel   context.CancelFunc
	wg       sync.WaitGroup
	mu       sync.RWMutex
}

// NewWorker creates a Worker for the given Queue.
func NewWorker(queue *Queue) *Worker {
	return &Worker{
		queue:    queue,
		handlers: make(map[string]HandlerFunc),
	}
}

// Register binds a handler to a job type.
func (w *Worker) Register(jobType string, handler HandlerFunc) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.handlers[jobType] = handler
}

// Start launches numWorkers goroutines that continuously dequeue and dispatch.
func (w *Worker) Start(ctx context.Context, numWorkers int) {
	ctx, w.cancel = context.WithCancel(ctx)
	for i := 0; i < numWorkers; i++ {
		w.wg.Add(1)
		go w.loop(ctx, i)
	}
	slog.Info("worker: started", "num_workers", numWorkers)
}

// Stop cancels the context and waits for all workers to finish.
func (w *Worker) Stop() {
	if w.cancel != nil {
		w.cancel()
	}
	w.wg.Wait()
	slog.Info("worker: stopped")
}

func (w *Worker) loop(ctx context.Context, id int) {
	defer w.wg.Done()
	slog.Debug("worker: goroutine started", "id", id)

	for {
		select {
		case <-ctx.Done():
			slog.Debug("worker: goroutine stopped", "id", id)
			return
		default:
		}

		job, err := w.queue.Dequeue(ctx, 5*time.Second)
		if err != nil {
			slog.Error("worker: dequeue error", "id", id, "error", err)
			continue
		}
		if job == nil {
			continue // timeout, loop back
		}

		w.dispatch(ctx, id, job)
	}
}

func (w *Worker) dispatch(ctx context.Context, id int, job *Job) {
	w.mu.RLock()
	handler, ok := w.handlers[job.Type]
	w.mu.RUnlock()

	if !ok {
		slog.Warn("worker: no handler", "type", job.Type, "id", id)
		return
	}

	slog.Info("worker: processing job", "type", job.Type, "job_id", job.ID, "worker", id)
	if err := handler(ctx, job); err != nil {
		slog.Error("worker: job failed", "type", job.Type, "job_id", job.ID, "error", err)
		// TODO: push to a dead-letter queue after max retries
	} else {
		slog.Info("worker: job completed", "type", job.Type, "job_id", job.ID)
	}
}
