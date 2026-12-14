// Package acp manages reusable AGY processes with one isolated session per turn.
package acp

import (
	"bufio"
	"io"
	"os"
	"os/exec"
	"sync"
	"time"
)

type workerProcess struct {
	pool    *Pool
	cmd     *exec.Cmd
	in      io.WriteCloser
	lines   *bufio.Scanner
	seq     int
	idle    *time.Timer
	retired bool
}

// Pool is safe for concurrent use. Its zero value is ready to use.
type Pool struct {
	mu      sync.Mutex
	workers map[*workerProcess]bool // true while leased to one caller
}

// Caller holds pool.mu.
func (pool *Pool) discard(worker *workerProcess) {
	if _, ok := pool.workers[worker]; !ok {
		return
	}
	delete(pool.workers, worker)
	if worker.idle != nil {
		worker.idle.Stop()
	}
	worker.cmd.Process.Kill()
	worker.in.Close()
}

// Retire drains busy workers and immediately stops idle ones.
func (pool *Pool) Retire() {
	pool.mu.Lock()
	defer pool.mu.Unlock()
	for worker, busy := range pool.workers {
		if busy {
			worker.retired = true
		} else {
			pool.discard(worker)
		}
	}
}

// Reset terminates all workers, including active sessions.
func (pool *Pool) Reset() {
	pool.mu.Lock()
	defer pool.mu.Unlock()
	for worker := range pool.workers {
		pool.discard(worker)
	}
}

// Acquire leases a worker. The caller must invoke Run exactly once.
func (pool *Pool) Acquire(command func(...string) *exec.Cmd) (*workerProcess, error) {
	pool.mu.Lock()
	defer pool.mu.Unlock()
	for worker, busy := range pool.workers {
		if !busy && worker.idle.Stop() {
			pool.workers[worker] = true
			return worker, nil
		}
	}
	dir, err := os.MkdirTemp("", "agybridge-acp-")
	if err != nil {
		return nil, err
	}
	cmd := command("acp", "--stdio", "--sandbox", "--include-default-customizations=false")
	cmd.Dir = dir
	in, err := cmd.StdinPipe()
	if err != nil {
		os.RemoveAll(dir)
		return nil, err
	}
	reader, writer, err := os.Pipe()
	if err != nil {
		in.Close()
		os.RemoveAll(dir)
		return nil, err
	}
	cmd.Stdout = writer
	err = cmd.Start()
	writer.Close()
	if err != nil {
		reader.Close()
		in.Close()
		os.RemoveAll(dir)
		return nil, err
	}
	worker := &workerProcess{pool: pool, cmd: cmd, in: in, lines: bufio.NewScanner(reader)}
	worker.lines.Buffer(nil, 16<<20)
	if pool.workers == nil {
		pool.workers = make(map[*workerProcess]bool)
	}
	pool.workers[worker] = true
	go func() {
		cmd.Wait()
		pool.mu.Lock()
		pool.discard(worker)
		pool.mu.Unlock()
		reader.Close()
		os.RemoveAll(dir)
	}()
	return worker, nil
}

func (pool *Pool) release(worker *workerProcess, reuse bool) {
	pool.mu.Lock()
	defer pool.mu.Unlock()
	if !pool.workers[worker] {
		return
	}
	if !reuse || worker.retired {
		pool.discard(worker)
		return
	}
	pool.workers[worker] = false
	worker.idle = time.AfterFunc(10*time.Minute, func() {
		pool.mu.Lock()
		defer pool.mu.Unlock()
		pool.discard(worker)
	})
}
