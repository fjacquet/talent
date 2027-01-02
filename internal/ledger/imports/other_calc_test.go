package imports

import (
	"slices"
	"testing"
)

// One line takes one operation at most: rows beyond the operations of another kind of file are new.
func TestOneLineTakesOneOperation(t *testing.T) {
	for name, c := range map[string]struct {
		rows, lines []int
		want        []bool
	}{
		"two operations, three lines":         {[]int{5, 5, 5}, []int{5, 5}, []bool{true, true, false}},
		"more operations than lines":          {[]int{5}, []int{5, 5}, []bool{true}},
		"the row of the very day is asked":    {[]int{3, 5}, []int{5}, []bool{false, true}},
		"as many as can be, before the day":   {[]int{5, 8}, []int{2, 5}, []bool{true, true}},
		"too far":                             {[]int{10}, []int{2}, []bool{false}},
		"in whatever order the file has them": {[]int{8, 5}, []int{2, 5}, []bool{true, true}},
	} {
		if got := claim(c.rows, c.lines); !slices.Equal(got, c.want) {
			t.Errorf("%s: %v, want %v", name, got, c.want)
		}
	}
}
