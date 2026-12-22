package commands

import (
	"math/rand"
	"testing"
)

// pairwise returns rows that pick one value (an index) per dimension, so
// that every pair of values of any two dimensions is in some row. sizes
// are the dimensions' numbers of values. It is greedy: each row starts from
// a pair nothing has covered and takes, dimension by dimension, the value
// that covers the most new pairs. The same seed gives the same rows.
func pairwise(sizes []int, seed int64) [][]int {
	r := rand.New(rand.NewSource(seed))
	type pair struct{ d1, v1, d2, v2 int }
	key := func(d1, v1, d2, v2 int) pair {
		if d1 > d2 {
			d1, v1, d2, v2 = d2, v2, d1, v1
		}
		return pair{d1, v1, d2, v2}
	}
	open := map[pair]bool{}
	var order []pair
	for d1 := range sizes {
		for d2 := d1 + 1; d2 < len(sizes); d2++ {
			for v1 := range sizes[d1] {
				for v2 := range sizes[d2] {
					p := pair{d1, v1, d2, v2}
					open[p] = true
					order = append(order, p)
				}
			}
		}
	}
	r.Shuffle(len(order), func(i, j int) { order[i], order[j] = order[j], order[i] })
	var rows [][]int
	for _, p := range order {
		if !open[p] {
			continue
		}
		row := make([]int, len(sizes))
		for i := range row {
			row[i] = -1
		}
		row[p.d1], row[p.d2] = p.v1, p.v2
		for _, d := range r.Perm(len(sizes)) {
			if row[d] >= 0 {
				continue
			}
			best, most := 0, -1
			for _, v := range r.Perm(sizes[d]) {
				covers := 0
				for e, w := range row {
					if w >= 0 && open[key(d, v, e, w)] {
						covers++
					}
				}
				if covers > most {
					best, most = v, covers
				}
			}
			row[d] = best
		}
		for d1, v1 := range row {
			for d2 := d1 + 1; d2 < len(row); d2++ {
				delete(open, pair{d1, v1, d2, row[d2]})
			}
		}
		rows = append(rows, row)
	}
	return rows
}

func TestPairwiseCoversEveryPair(t *testing.T) {
	t.Parallel()
	sizes := []int{5, 1, 3, 4, 2}
	rows := pairwise(sizes, 1)
	for d1 := range sizes {
		for d2 := d1 + 1; d2 < len(sizes); d2++ {
			seen := map[[2]int]bool{}
			for _, r := range rows {
				seen[[2]int{r[d1], r[d2]}] = true
			}
			if len(seen) != sizes[d1]*sizes[d2] {
				t.Errorf("dimensions %d and %d: %d of %d pairs", d1, d2, len(seen), sizes[d1]*sizes[d2])
			}
		}
	}
	if len(rows) > 40 {
		t.Errorf("%d rows for 20 pairs in the largest two", len(rows))
	}
}
