package watch

import (
	"testing"
	"time"

	"github.com/kellyson71/supaco-cli/internal/api"
)

func TestArchived(t *testing.T) {
	now := time.Date(2026, 11, 19, 12, 0, 0, 0, time.Local)
	item := func(due time.Time, kept bool) *Item {
		return &Item{Task: api.Task{Due: due}, Kept: kept}
	}
	cases := []struct {
		name string
		it   *Item
		want bool
	}{
		{"sem prazo", item(time.Time{}, false), false},
		{"atrasada há 3 dias", item(now.AddDate(0, 0, -3), false), false},
		{"atrasada há 8 dias", item(now.AddDate(0, 0, -8), false), true},
		{"atrasada há 8 dias, restaurada", item(now.AddDate(0, 0, -8), true), false},
	}
	for _, c := range cases {
		if got := c.it.Archived(now); got != c.want {
			t.Errorf("%s: Archived = %v, quer %v", c.name, got, c.want)
		}
	}
}
