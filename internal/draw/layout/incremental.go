package layout

import "slices"

func (lay *Layout) initial(side int) []run {
	if lay.px == 0 || lay.rowCount() != 1 {
		return lay.flatten(side)
	}
	if lay.natural[side] == nil {
		lay.natural[side] = lay.flatten(side)
	}
	return slices.Clone(lay.natural[side])
}

// reuse coordinates only when the same number of spans still fit at the same widths.
func (lay *Layout) reposition() bool {
	if !lay.positioned || lay.px == 0 || lay.rowCount() != 1 {
		return false
	}
	for side, dirty := range lay.dirty {
		if !dirty {
			continue
		}
		start, end := lay.ranges[side][0], lay.ranges[side][1]
		if end <= start {
			return false
		}
		row := lay.scratch[side][:0]
		lay.scratch[side] = nil
		runs := lay.flatten(side)
		lay.natural[side] = runs
		for _, r := range runs {
			if len(r.grid) > 0 {
				row = append(row, r.grid[0]...)
			} else {
				row = append(row, r.cells...)
			}
		}
		if len(row) != end-start {
			return false
		}
		lay.resolveNeighbors(row)
		for i, c := range row {
			if cellCols(c) != lay.state[0][start+i].advance {
				return false
			}
		}
		for i, c := range row {
			old := &lay.state[0][start+i]
			c.x, c.advance = old.x, old.advance
			*old = c
		}
		clear(row)
		if cap(row) <= max(512, 2*lay.width) {
			lay.scratch[side] = row[:0]
		}
	}
	lay.dirty = [3]bool{}

	return true
}
