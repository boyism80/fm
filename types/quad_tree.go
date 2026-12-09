package types

import (
	"golang.org/x/exp/constraints"
)

type AnySpatial[T constraints.Integer] interface {
	Bounds() Rect[T]
}

const (
	NW = iota
	NE
	SW
	SE
)

type QuadTreeNode[T constraints.Integer, U AnySpatial[T]] struct {
	Bounds   Rect[T]
	Items    []U
	Children [4]*QuadTreeNode[T, U]
	Depth    int
}

const (
	maxDepth = 8
)

func NewQuadTreeNode[T constraints.Integer, U AnySpatial[T]](bounds Rect[T], depth int) *QuadTreeNode[T, U] {
	return &QuadTreeNode[T, U]{Bounds: bounds, Depth: depth, Items: []U{}}
}

// quadrant is the bounds of child idx of n.
func (n *QuadTreeNode[T, U]) quadrant(idx int) Rect[T] {
	midX, midY := (n.Bounds.Left+n.Bounds.Right)/2, (n.Bounds.Top+n.Bounds.Bottom)/2
	switch idx {
	case NW:
		return Rect[T]{n.Bounds.Left, n.Bounds.Top, midX, midY}
	case NE:
		return Rect[T]{midX + 1, n.Bounds.Top, n.Bounds.Right, midY}
	case SW:
		return Rect[T]{n.Bounds.Left, midY + 1, midX, n.Bounds.Bottom}
	default:
		return Rect[T]{midX + 1, midY + 1, n.Bounds.Right, n.Bounds.Bottom}
	}
}

// Insert puts item in the deepest node whose quadrant holds it whole. A child is made only when an item goes in it, so
// a query walks no empty quadrant.
func (n *QuadTreeNode[T, U]) Insert(item U) bool {
	b := item.Bounds()
	if !n.Bounds.Intersects(b) {
		return false
	}
	if n.Depth >= maxDepth {
		n.Items = append(n.Items, item)
		return true
	}
	for idx := range n.Children {
		if q := n.quadrant(idx); q.ContainsRect(b) {
			if n.Children[idx] == nil {
				n.Children[idx] = NewQuadTreeNode[T, U](q, n.Depth+1)
			}
			return n.Children[idx].Insert(item)
		}
	}
	n.Items = append(n.Items, item)
	return true
}

func (n *QuadTreeNode[T, U]) QueryRange(r Rect[T], out *[]U) {
	if !n.Bounds.Intersects(r) {
		return
	}
	for _, item := range n.Items {
		if r.Intersects(item.Bounds()) {
			*out = append(*out, item)
		}
	}
	for _, c := range n.Children {
		if c != nil {
			c.QueryRange(r, out)
		}
	}
}
