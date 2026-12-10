package lamenv

import (
	"fmt"
	"reflect"
	"strconv"
	"strings"
)

type nodeKind uint

const (
	root nodeKind = iota
	node
	nodeSquashed
	leaf
	// deadLeaf will design a leaf which is not the end of a tree but more a node where we cannot determinate what is coming next
	deadLeaf
)

// sliceIndex is the token standing for the index of a slice element in the value of a ring.
// It matches an index written the way the decoder writes it (see isSliceIndex).
// It contains lowercase letters, so it can't be confused with the name of a field, which is uppercased.
const sliceIndex = "<index>"

// ring will represent the struct hold by reflect.Type
type ring struct {
	kind     nodeKind
	value    string
	children []*ring
}

func newRing(t reflect.Type, tag []string) *ring {
	root := &ring{
		kind: root,
	}
	b := &ringBuilder{
		tag:   tag,
		built: make(map[reflect.Type][]builtStruct),
	}
	b.build(root, t, nil)
	// The children of a ring can only be shared once the tree is complete, otherwise they would be partial.
	for _, s := range b.shared {
		s.from.children = s.to.children
	}
	return root
}

// ringBuilder builds the ring representing a type.
type ringBuilder struct {
	tag []string
	// built contains the rings built for each struct type.
	// They are used to stop the recursion on a self-referencing type.
	built map[reflect.Type][]builtStruct
	// shared contains the rings sharing the children of a ring built for the same struct type.
	shared []sharedChildren
}

// builtStruct is a ring built for a struct type.
type builtStruct struct {
	r *ring
	// inlined contains the struct types inlined one into the other since the last ring with a value, before this one.
	// The children of the ring depend on them, since a struct type inlined into itself is left without children.
	inlined []reflect.Type
}

// sharedChildren is a ring sharing the children of the ring built for the same struct type,
// with the same struct types inlined before it.
type sharedChildren struct {
	from *ring
	to   *ring
}

// build fills the ring r with the structure of the type t.
// inlined contains the struct types inlined one into the other since the last ring with a value.
func (b *ringBuilder) build(r *ring, t reflect.Type, inlined []reflect.Type) {
	if containsItself(t) {
		// The elements of a slice only containing slices of itself, like "type S []S", never end with a value.
		// So the ring is left without children, which also stops the recursion.
		// The decoder can still read such a slice from one variable through encoding.TextUnmarshaler,
		// but the parser doesn't model the types read this way yet (see the note in the docs of Unmarshaler).
		return
	}
	switch t.Kind() {
	case reflect.Ptr:
		if t.Elem().Kind() == reflect.Pointer {
			// Like the method decode, only one pointer is followed: a pointer to a pointer is read like a leaf.
			// It also stops the recursion on a pointer to itself, like "type P *P".
			r.kind = leaf
			return
		}
		b.build(r, t.Elem(), inlined)
	case reflect.Slice,
		reflect.Array:
		if len(r.value) > 0 {
			r.value = r.value + "_" + sliceIndex
		} else {
			r.value = sliceIndex
		}
		b.build(r, t.Elem(), inlined)
	case reflect.Struct:
		if len(r.value) > 0 {
			// the struct type is not inlined into the previous ones.
			inlined = nil
		}
		if containsType(inlined, t) {
			// The struct type is inlined into itself: the ring doesn't bring anything new, so it is left without children.
			return
		}
		for _, previous := range b.built[t] {
			if sameTypes(previous.inlined, inlined) {
				// The ring has the same children as the ring built previously for the struct type.
				// Sharing them stops the recursion when the struct type is referencing itself.
				b.shared = append(b.shared, sharedChildren{from: r, to: previous.r})
				return
			}
		}
		b.built[t] = append(b.built[t], builtStruct{r: r, inlined: inlined})
		// the full slice expression makes append copy the slice, which is shared with other rings.
		inlined = append(inlined[:len(inlined):len(inlined)], t)
		for i := 0; i < t.NumField(); i++ {
			if len(t.Field(i).PkgPath) > 0 {
				// the field is not exported, so no need to look at it as we won't be able to set it in a later stage
				continue
			}
			field := t.Field(i)
			var fieldName string
			tags, ok := lookupTag(field.Tag, b.tag)
			kind := node
			if ok {
				fieldName = tags[0]
				tags = tags[1:]
				if fieldName == "-" {
					continue
				}
				if containStr(tags, squash) || containStr(tags, inline) {
					// in this case it just means the next node won't provide any additional value
					fieldName = ""
					kind = nodeSquashed
				}
			} else {
				fieldName = field.Name
			}
			node := &ring{
				kind:  kind,
				value: strings.ToUpper(fieldName),
			}
			b.build(node, field.Type, inlined)
			r.children = append(r.children, node)
		}
	case reflect.Map,
		reflect.Interface:
		r.kind = deadLeaf
	default:
		r.kind = leaf
	}
}

// containsItself returns true if t is a slice or an array type containing itself, like "type S []S" or "type S []*S".
// Like the method build, it follows the slices, the arrays and the pointers not pointing to a pointer.
func containsItself(t reflect.Type) bool {
	if t.Kind() != reflect.Slice && t.Kind() != reflect.Array {
		return false
	}
	seen := make(map[reflect.Type]bool)
	for e := t.Elem(); !seen[e]; e = e.Elem() {
		if e == t {
			return true
		}
		isPointer := e.Kind() == reflect.Pointer && e.Elem().Kind() != reflect.Pointer
		if !isPointer && e.Kind() != reflect.Slice && e.Kind() != reflect.Array {
			return false
		}
		seen[e] = true
	}
	// the elements contain themselves without containing t, like the elements of []S: it is found when building them.
	return false
}

// containsType returns true if the type t is in the list types.
func containsType(types []reflect.Type, t reflect.Type) bool {
	for _, c := range types {
		if c == t {
			return true
		}
	}
	return false
}

// sameTypes returns true if both lists contain the same types, in any order.
// None of them contains the same type twice.
func sameTypes(a []reflect.Type, b []reflect.Type) bool {
	if len(a) != len(b) {
		return false
	}
	for _, t := range a {
		if !containsType(b, t) {
			return false
		}
	}
	return true
}

type possiblePrefix struct {
	// value is the actual value of the prefix
	value string
	// endPos is the position of the last part matching the value used to calculate the prefix
	endPos int
}

func findPrefixes(parts []string, pos int, value string) []possiblePrefix {
	var result []possiblePrefix
	for i := pos; i < len(parts); i++ {
		matched, p := consumePart(parts, i, value)
		if matched && i > 0 {
			result = append(result, possiblePrefix{
				value:  strings.Join(parts[:i], "_"),
				endPos: p,
			})
		}
	}
	return result
}

// consumePart returns true if the parts starting at the position pos match the value,
// and the position of the last part matching it.
func consumePart(parts []string, pos int, value string) (bool, int) {
	tokens := strings.Split(value, "_")
	if pos+len(tokens) > len(parts) {
		return false, 0
	}
	for i, token := range tokens {
		part := parts[pos+i]
		if token == sliceIndex {
			if !isSliceIndex(part) {
				return false, 0
			}
		} else if part != token {
			return false, 0
		}
	}
	return true, pos + len(tokens) - 1
}

// isSliceIndex returns true if the part is a slice index, written like the decoder does.
func isSliceIndex(part string) bool {
	i, err := strconv.Atoi(part)
	return err == nil && i >= 0 && strconv.Itoa(i) == part
}

// guessPrefix is a way to determinate what is the missing prefix key that would complete the parts in order to have a complete ring
func guessPrefix(parts []string, r *ring) (string, error) {
	if r.kind != root && r.kind != leaf {
		return "", fmt.Errorf("unable to determinate the number of paths, ring is not the root or a leaf")
	}

	if r.kind == leaf {
		if len(r.value) == 0 {
			return strings.Join(parts, "_"), nil
		}
		for _, prefix := range findPrefixes(parts, 0, r.value) {
			// since it's a leaf, the parts must end with the value of the ring.
			if prefix.endPos+1 == len(parts) {
				return prefix.value, nil
			}
		}
		// the parts don't end with the value of the ring, so they don't match the value of the map.
		return "", nil
	}
	// here we have to make a bfs (breadth-first search) into the tree that would stop once it doesn't find any child that has an empty value.
	return bfs(parts, r)
}

func bfs(parts []string, r *ring) (string, error) {
	nodes := []*ring{r}
	// treatments counts the treatments of each ring. The rings built for the same struct type share their children
	// (see newRing), so a ring can be reached through a number of inline fields growing exponentially with their depth.
	// A ring is treated the same way whatever the path reaching it, so it brings the same number of paths each time:
	// after two treatments, either it brought none, or the search has already returned the error for several paths.
	// So a ring is only treated twice.
	treatments := make(map[*ring]int)
	var result string
	var paths uint64 = 0
	for len(nodes) > 0 {
		current := nodes[0]
		// Remove the first element of the file, since it is currently treated
		nodes = nodes[1:]
		if treatments[current] == 2 {
			continue
		}
		treatments[current]++
		if len(current.value) == 0 {
			// in that case we are putting all its children to be treated.
			nodes = append(nodes, current.children...)
			// and then we move to the next ring since the current node won't help to guess which prefix do we need
			continue
		}
		// treatment of the current node
		prefixes := findPrefixes(parts, 0, current.value)
		switch current.kind {
		case leaf:
			for _, prefix := range prefixes {
				// since it's a leaf, that means there would be nothing after this node. So the parts must be totally consumed by the prefix + the value of the current ring.
				// Otherwise it's not a correct prefix.
				if prefix.endPos+1 == len(parts) {
					paths++
					if paths > 1 {
						return "", fmt.Errorf("too many possibilities available when choosing the key '%s'", prefix.value)
					}
					// this prefix leads to the only path found so far.
					result = prefix.value
				}
			}
		case deadLeaf:
			for _, prefix := range prefixes {
				// since it's a deadLeaf, that means there would be something after this node. So the parts cannot be totally consumed by the prefix + the value of the current ring.
				// Otherwise it's not a correct prefix.
				if prefix.endPos+1 < len(parts) {
					paths++
					if paths > 1 {
						return "", fmt.Errorf("too many possibilities available when choosing the key '%s'", prefix.value)
					}
					// this prefix leads to the only path found so far.
					result = prefix.value
				}
			}
		default:
			// Test every possible path for each prefix find.
			// And hope there would one or less possible path at the end.
			for _, prefix := range prefixes {
				pathsBefore := paths
				for _, child := range current.children {
					pathPossibility(parts, prefix.endPos+1, child, &paths)
					if paths > 1 {
						return "", fmt.Errorf("too many possibilities available when choosing the key '%s'", prefix.value)
					}
				}
				// Only keep the prefix if it is the one leading to the path found.
				// Otherwise, a later prefix without any path would override the right one.
				if paths > pathsBefore {
					result = prefix.value
				}
			}
		}
	}
	return result, nil
}

// pathPossibility will add to result the number of possible path depending of the available tree and the given parts.
// The number added is capped to 2, since it's enough to know there are several possible paths.
func pathPossibility(parts []string, pos int, r *ring, result *uint64) {
	c := &pathCounter{
		parts:  parts,
		counts: make(map[pathStart]uint64),
	}
	*result = *result + c.count(pos, r)
}

// pathStart is a ring associated to the position in the parts where the ring has to match.
type pathStart struct {
	r   *ring
	pos int
}

// pathCounter counts the possible paths matching the parts.
// With a self-referencing type, the same ring can be reached at the same position through a number of paths
// growing exponentially with the number of parts. So the number of paths from a ring at a position is only calculated once.
type pathCounter struct {
	parts  []string
	counts map[pathStart]uint64
}

func (c *pathCounter) count(pos int, r *ring) uint64 {
	start := pathStart{r: r, pos: pos}
	if n, ok := c.counts[start]; ok {
		return n
	}
	n := c.countFrom(pos, r)
	c.counts[start] = n
	return n
}

func (c *pathCounter) countChildren(pos int, r *ring) uint64 {
	var n uint64
	for _, child := range r.children {
		n += c.count(pos, child)
		if n > 1 {
			return 2
		}
	}
	return n
}

func (c *pathCounter) countFrom(pos int, r *ring) uint64 {
	parts := c.parts
	if len(r.value) > 0 {
		if pos >= len(parts) {
			// we are outside of the given parts, so it means there is no path that is matching the given parts
			return 0
		}
		// here we have to determinate if value is a concatenation of multiple value of parts
		// If it's not the case, then the path doesn't exist
		matched, p := consumePart(parts, pos, r.value)
		if !matched {
			// as the value doesn't match any aggregation, then the path doesn't exist
			return 0
		}
		pos = p
		switch r.kind {
		case deadLeaf:
			// here we can only say the path exists if we didn't consume all the parts
			// If you have a map for example, then that means it requires at least one key to set, so at least one more value in the parts.
			// So if the position +1 exceed the size of the parts, then there is no remaining key for the value of the map.
			if pos+1 < len(parts) {
				return 1
			}
		case leaf:
			// if it is a leaf, then the path exists only if the parts are totally consumed
			if pos+1 == len(parts) {
				return 1
			}
		case node,
			nodeSquashed:
			// if it is a node, then we just have to increase the position and restart the calculation for each child
			return c.countChildren(pos+1, r)
		}
		return 0
	}
	switch r.kind {
	case deadLeaf:
		// so the value is empty and it is a deadLeaf. Which means it doesn't matter what is the remaining parts, the path exists.
		return 1
	case leaf:
		// here the path exists only if we reached the end of the parts, since it means that the value would come from the parent ring
		if pos == len(parts) {
			return 1
		}
	case nodeSquashed:
		// here we just have to ignore the current ring and move to the next one without increasing the position
		return c.countChildren(pos, r)
	}
	// a node without value cannot exist at this point, so it's better to say there is no path that would match this possibility
	return 0
}
