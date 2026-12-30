package application

import (
	"fmt"
	"slices"
	"time"

	"github.com/felixgeelhaar/roady/pkg/domain/planning"
)

type FigurePeriod struct {
	Since   string         `json:"since"`
	By      string         `json:"by"`
	Buckets []FigureBucket `json:"buckets"`
}

type FigureBucket struct {
	From  string `json:"from"`
	Added int    `json:"added"`
	Done  int    `json:"done"`
}

type FigurePace struct {
	Tasks             int      `json:"tasks"`
	MedianHours       *float64 `json:"median_hours"`
	SlowestTenthHours *float64 `json:"slowest_tenth_hours"`
}

func figurePeriod(now time.Time, since *time.Time, by string, tasks []FigureTask) FigurePeriod {
	step := 1
	if by == "week" {
		step = 7
	}
	first := since
	buckets := map[time.Time]FigureBucket{}
	count := func(at *time.Time, added bool) {
		if at == nil {
			return
		}
		day := figureCalendarDay(*at)
		if since != nil && day.Before(*since) {
			return
		}
		if first == nil || day.Before(*first) {
			first = &day
		}
		from := bucketDay(day, step)
		bucket := buckets[from]
		if added {
			bucket.Added++
		} else {
			bucket.Done++
		}
		buckets[from] = bucket
	}
	for _, t := range tasks {
		if t.Status != planning.BoardCanceled {
			count(t.Created, true)
			count(t.Done, false)
		}
	}
	today := figureCalendarDay(now)
	if first == nil {
		day := bucketDay(today, step)
		first = &day
	}
	out := FigurePeriod{Since: first.Format(time.DateOnly), By: by, Buckets: []FigureBucket{}}
	for day := bucketDay(*first, step); !day.After(today); day = day.AddDate(0, 0, step) {
		bucket := buckets[day]
		bucket.From = day.Format(time.DateOnly)
		out.Buckets = append(out.Buckets, bucket)
	}
	return out
}

// Use the date in the reporting zone. Represent it in UTC because some
// zones change their clocks at midnight, making local midnight ambiguous.
func figureCalendarDay(at time.Time) time.Time {
	year, month, day := at.Date()
	return time.Date(year, month, day, 0, 0, 0, 0, time.UTC)
}

func bucketDay(day time.Time, step int) time.Time {
	if step == 7 {
		offset := (int(day.Weekday()) + 6) % 7
		return day.AddDate(0, 0, -offset)
	}
	return day
}

func (f *Figures) figurePace() FigurePace {
	var hours []float64
	for _, t := range f.Tasks {
		if t.Started != nil && t.Done != nil && !t.Done.Before(*t.Started) {
			hours = append(hours, t.Done.Sub(*t.Started).Hours())
		}
	}
	slices.Sort(hours)
	n := len(hours)
	out := FigurePace{Tasks: n}
	if n > 0 {
		median := (hours[(n-1)/2] + hours[n/2]) / 2
		out.MedianHours = &median
	} else {
		f.unknown("start_to_done.median_hours", "no tasks with a recorded start and current completion")
	}
	switch {
	case n >= 10:
		slowest := hours[n-(n+9)/10]
		out.SlowestTenthHours = &slowest
	case n == 1:
		f.unknown("start_to_done.slowest_tenth_hours", "1 task, needs 10")
	default:
		f.unknown("start_to_done.slowest_tenth_hours", fmt.Sprintf("%d tasks, needs 10", n))
	}
	return out
}
