package main

import (
	"testing"
	"time"
)

func TestSlideshowStepsAndWraps(t *testing.T) {
	s := NewSlideshow(10 * time.Second)
	if got := s.Step(time.Now(), 1); got != "" {
		t.Fatalf("without photos = %q, want none", got)
	}
	s.SetPhotos([]string{"a", "b", "c"})
	for _, move := range []struct {
		by   int
		want string
	}{{1, "a"}, {1, "b"}, {-1, "a"}, {-1, "c"}, {1, "a"}} {
		if got := s.Step(time.Now(), move.by); got != move.want {
			t.Fatalf("Step(%d) = %q, want %q", move.by, got, move.want)
		}
	}
}

func TestSlideshowKeepsItsPlaceWhenPhotosChange(t *testing.T) {
	for name, test := range map[string]struct {
		photos []string
		want   string
	}{
		"unchanged":          {[]string{"a", "c", "e"}, "e"},
		"added before":       {[]string{"a", "b", "c", "e"}, "e"},
		"added after":        {[]string{"a", "c", "d", "e"}, "d"},
		"current deleted":    {[]string{"a", "e"}, "e"},
		"everything changed": {[]string{"x", "y"}, "x"},
	} {
		t.Run(name, func(t *testing.T) {
			s := NewSlideshow(time.Second)
			s.SetPhotos([]string{"a", "c", "e"})
			s.Step(time.Now(), 2) // on "c"
			s.SetPhotos(test.photos)
			if got := s.Current(); got != "c" {
				t.Fatalf("photo on show = %q, want c", got)
			}
			if got := s.Step(time.Now(), 1); got != test.want {
				t.Fatalf("next = %q, want %q", got, test.want)
			}
		})
	}
}

func TestSlideshowIntervalRestartsAfterATap(t *testing.T) {
	start := time.Now()
	s := NewSlideshow(10 * time.Second)
	if s.Due(start) {
		t.Fatal("due without photos")
	}
	s.SetPhotos([]string{"a", "b", "c"})
	if !s.Due(start) {
		t.Fatal("the first photo should be due at once")
	}
	s.Step(start, 1)
	s.Step(start.Add(9*time.Second), 1) // a tap just before the next photo
	if s.Due(start.Add(11 * time.Second)) {
		t.Fatal("due 2s after a tap, want the full interval")
	}
	if !s.Due(start.Add(19 * time.Second)) {
		t.Fatal("not due a full interval after the tap")
	}
}
