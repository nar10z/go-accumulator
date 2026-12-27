/*
 * Copyright (c) 2023.
 *
 * License MIT (https://raw.githubusercontent.com/nar10z/go-accumulator/main/LICENSE)
 *
 * Developed thanks to Nikita Terentyev (nar10z). Use it for good, and let your code work without problems!
 */

package main

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	goaccum "github.com/nar10z/go-accumulator/v2"
)

func main() {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()

	const (
		countSync  = 4
		countAsync = 3
	)

	accumulator := goaccum.New[string](3, time.Second, 200*time.Millisecond, func(ctx context.Context, events []string) error {
		fmt.Printf("Start flush %d events:\n", len(events))
		for _, e := range events {
			fmt.Printf(" - %s\n", e)
		}
		fmt.Printf("Finish\n%s\n", strings.Repeat("-", 20))
		return nil
	})

	var wg sync.WaitGroup

	wg.Go(func() {
		for i := range countAsync {
			if err := accumulator.AddAsync(ctx, fmt.Sprintf("async #%d", i)); err != nil {
				fmt.Printf("failed add event: %v\n", err)
			}
		}
	})

	for i := range countSync {
		wg.Go(func() {
			if err := accumulator.AddSync(ctx, fmt.Sprintf("sync #%d", i)); err != nil {
				fmt.Printf("failed add event: %v\n", err)
			}
		})
	}

	wg.Wait()

	accumulator.Stop()
}
