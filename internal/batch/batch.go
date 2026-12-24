package batch

import (
	"runtime"
	"sync"
)

const (
	Size    = 500
	Workers = 8
)

func Ordered[T any](n int, work func(from, to int) T, use func(T)) {
	workers := min(Workers, runtime.GOMAXPROCS(0))
	for start := 0; start < n; start += Size * workers {
		end := min(start+Size*workers, n)
		results := make([]T, (end-start+Size-1)/Size)
		var wait sync.WaitGroup
		for i := range results {
			from := start + i*Size
			wait.Go(func() { results[i] = work(from, min(from+Size, n)) })
		}
		wait.Wait()
		for _, r := range results {
			use(r)
		}
	}
}
