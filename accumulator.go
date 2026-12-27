/*
 * Copyright (c) 2023.
 *
 * License MIT (https://raw.githubusercontent.com/nar10z/go-accumulator/main/LICENSE)
 *
 * Developed thanks to Nikita Terentyev (nar10z). Use it for good, and let your code work without problems!
 */

package goaccum

import (
	"context"
	"fmt"
	"sync"
	"sync/atomic"
	"time"
)

const (
	defaultFlushSize     = 1000
	defaultFlushInterval = 250 * time.Millisecond
)

// New creates a new Accumulator.
//
//   - flushSize: maximum batch size (0 = 1000).
//   - flushInterval: interval between flushes (0 = 250ms).
//   - flushTimeout: timeout for executing flushFunc (0 = flushInterval).
//   - flushFunc: batch processing function (nil = no-op).
func New[T any](
	flushSize uint,
	flushInterval time.Duration,
	flushTimeout time.Duration,
	flushFunc FlushExec[T],
) *Accumulator[T] {
	if flushSize == 0 {
		flushSize = defaultFlushSize
	}

	if flushInterval <= 0 {
		flushInterval = defaultFlushInterval
	}

	if flushTimeout <= 0 {
		flushTimeout = flushInterval
	}

	if flushFunc == nil {
		flushFunc = noop[T]
	}

	a := &Accumulator[T]{
		flushFunc:    flushFunc,
		flushTimeout: flushTimeout,
		chEvents:     make(chan eventExtended[T], flushSize),
		chDone:       make(chan struct{}),
	}

	go a.startFlusher(flushInterval, int(flushSize))

	return a
}

type Accumulator[T any] struct {
	flushFunc    FlushExec[T]
	flushTimeout time.Duration

	chEvents chan eventExtended[T]
	chDone   chan struct{}
	chMu     sync.RWMutex

	isClose atomic.Bool
}

// AddAsync adds an event without waiting for the result.
// Returns an error if the accumulator is closed (ErrSendToClose) or the context is canceled.
func (a *Accumulator[T]) AddAsync(ctx context.Context, event T) (err error) {
	if a.isClose.Load() {
		return ErrSendToClose
	}

	if ctxErr := ctx.Err(); ctxErr != nil {
		return fmt.Errorf("AddAsync, check on write: %w", ctxErr)
	}

	locked := false
	defer func() {
		if locked {
			a.chMu.RUnlock()
		}
		// recover from panic caused by writing to a closed channel
		if r := recover(); r != nil {
			err = fmt.Errorf("AddAsync, recover: %v", r)
		}
	}()

	a.chMu.RLock()
	locked = true
	if a.isClose.Load() {
		locked = false
		a.chMu.RUnlock()
		return ErrSendToClose
	}

	select {
	case <-ctx.Done():
		locked = false
		a.chMu.RUnlock()
		return fmt.Errorf("AddAsync, check on write: %w", ctx.Err())
	case a.chEvents <- eventExtended[T]{e: event}:
		locked = false
		a.chMu.RUnlock()
		return nil
	}
}

// AddSync adds an event and blocks until the batch containing the event has been flushed.
// Returns an error if the accumulator is closed (ErrSendToClose) or the context is canceled.
// It returns a flushFunc error or a context error.
func (a *Accumulator[T]) AddSync(ctx context.Context, event T) (err error) {
	if ctxErr := ctx.Err(); ctxErr != nil {
		return fmt.Errorf("AddSync, check before: %w", ctxErr)
	}

	if a.isClose.Load() {
		return ErrSendToClose
	}

	e := eventExtended[T]{
		fallback: make(chan error, 1),
		e:        event,
	}

	locked := false
	defer func() {
		if locked {
			a.chMu.RUnlock()
		}
		// recover from panic caused by writing to a closed channel
		if r := recover(); r != nil {
			err = fmt.Errorf("AddSync, recover: %v", r)
		}
	}()

	a.chMu.RLock()
	locked = true
	if a.isClose.Load() {
		locked = false
		a.chMu.RUnlock()
		return ErrSendToClose
	}

	select {
	case <-ctx.Done():
		locked = false
		a.chMu.RUnlock()
		return fmt.Errorf("AddSync, check on write: %w", ctx.Err())
	case a.chEvents <- e:
		locked = false
		a.chMu.RUnlock()
	}

	select {
	case err = <-e.fallback:
		if err != nil {
			return fmt.Errorf("AddSync, check fallback: %w", err)
		}

		return nil
	case <-ctx.Done():
		return fmt.Errorf("AddSync, check fallback: %w", ctx.Err())
	}
}

// Stop gracefully terminates the accumulator.
// It blocks until the remaining events have been processed.
func (a *Accumulator[T]) Stop() {
	if a.isClose.CompareAndSwap(false, true) {
		a.chMu.Lock()
		close(a.chEvents)
		a.chMu.Unlock()
	}

	<-a.chDone
}

// IsClosed returns true if the accumulator has been stopped.
func (a *Accumulator[T]) IsClosed() bool {
	return a.isClose.Load()
}

func (a *Accumulator[T]) startFlusher(interval time.Duration, size int) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	batch := make([]eventExtended[T], 0, size)
	var origEvents []T

	flush := func() {
		if len(batch) == 0 {
			return
		}

		if origEvents == nil {
			origEvents = make([]T, 0, size)
		}

		a.flush(batch, origEvents)
		clear(batch)
		batch = batch[:0]
	}

	for {
		select {
		case e, ok := <-a.chEvents:
			if !ok {
				flush()
				close(a.chDone)
				return
			}

			batch = append(batch, e)
			if len(batch) >= size {
				flush()
			}
		case <-ticker.C:
			flush()
		}
	}
}

func (a *Accumulator[T]) flush(events []eventExtended[T], origEvents []T) {
	ctx, cancel := context.WithTimeout(context.Background(), a.flushTimeout)
	defer cancel()

	for i := range events {
		origEvents = append(origEvents, events[i].e)
	}

	err := a.flushFunc(ctx, origEvents)
	clear(origEvents)
	for i := range events {
		if events[i].fallback == nil {
			continue
		}

		select {
		case events[i].fallback <- err:
		default:
		}
	}
}
