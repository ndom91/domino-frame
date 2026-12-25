package main

import (
	"log"
	"slices"
	"time"
)

// frameStats logs how evenly frames are drawn, every ten seconds.
type frameStats struct {
	last, reported time.Time
	gaps           []time.Duration
}

func (s *frameStats) frame(now time.Time) {
	if !s.last.IsZero() {
		s.gaps = append(s.gaps, now.Sub(s.last))
	} else {
		s.reported = now
	}
	s.last = now

	elapsed := now.Sub(s.reported)
	if elapsed < 10*time.Second {
		return
	}
	slices.Sort(s.gaps)
	slow := 0
	for _, gap := range s.gaps {
		if gap > time.Second/frameRate*3/2 {
			slow++
		}
	}
	count := len(s.gaps)
	log.Printf("%.1f fps, 99%% of frames within %v, slowest %v, %d of %d late",
		float64(count)/elapsed.Seconds(),
		s.gaps[count*99/100].Round(100*time.Microsecond), s.gaps[count-1].Round(100*time.Microsecond), slow, count)
	s.gaps, s.reported = s.gaps[:0], now
}
