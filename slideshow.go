package main

import (
	"slices"
	"sync"
	"time"
)

// Slideshow decides which photo is on show and when to move on. It knows nothing
// about drawing, and is safe to use from several goroutines.
type Slideshow struct {
	interval time.Duration

	mu      sync.Mutex
	photos  []string // sorted
	index   int
	current string
	dueAt   time.Time
}

func NewSlideshow(interval time.Duration) *Slideshow {
	return &Slideshow{interval: interval, index: -1}
}

// SetPhotos replaces the photo list, which must be sorted, without losing the
// place in it.
func (s *Slideshow) SetPhotos(photos []string) {
	s.mu.Lock()
	defer s.mu.Unlock()

	index, found := slices.BinarySearch(photos, s.current)
	if !found {
		index-- // The current photo is gone; carry on with the one after it.
	}
	s.photos, s.index = photos, index
}

// Due reports whether it is time for the next photo.
func (s *Slideshow) Due(now time.Time) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.photos) > 0 && !now.Before(s.dueAt)
}

// Step moves by the given number of photos, wrapping around, and restarts the
// interval. It returns "" if there are no photos.
func (s *Slideshow) Step(now time.Time, by int) string {
	s.mu.Lock()
	defer s.mu.Unlock()

	count := len(s.photos)
	if count == 0 {
		return ""
	}
	s.index = ((s.index+by)%count + count) % count
	s.current = s.photos[s.index]
	s.dueAt = now.Add(s.interval)
	return s.current
}

// Current returns the photo on show, or "" before the first one.
func (s *Slideshow) Current() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.current
}
