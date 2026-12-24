//go:build race

package matrix

// raced says that the race detector is on. It makes the generator several
// times slower and sees nothing of the generated commands, which run in a
// program of their own. With it there are pairs and no more, and those only for
// the typical kinds and every other family; the run without it has them all.
const raced = true
