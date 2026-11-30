//go:build riscv64 && go1.21

/**
 * Copyright 2023 ByteDance Inc.
 *
 * Licensed under the Apache License, Version 2.0 (the "License");
 * you may not use this file except in compliance with the License.
 * You may obtain a copy of the License at
 *
 *     http://www.apache.org/licenses/LICENSE-2.0
 *
 * Unless required by applicable law or agreed to in writing, software
 * distributed under the License is distributed on an "AS IS" BASIS,
 * WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
 * See the License for the specific language governing permissions and
 * limitations under the License.
 */

package ast

import (
	"sort"
	"sync"
	"unsafe"
)

type nodeChunk [_DEFAULT_NODE_CAP]Node

type linkedNodes struct {
	head    nodeChunk
	tail    []*nodeChunk
	tailBuf [2]*nodeChunk
	size    int
}

func (self *linkedNodes) Cap() int {
	if self == nil {
		return 0
	}
	return (len(self.tail) + 1) * _DEFAULT_NODE_CAP
}

func (self *linkedNodes) Len() int {
	if self == nil {
		return 0
	}
	return self.size
}

func (self *linkedNodes) At(i int) *Node {
	if self == nil {
		return nil
	}
	if i >= 0 && i < self.size && i < _DEFAULT_NODE_CAP {
		return &self.head[i]
	} else if i >= _DEFAULT_NODE_CAP && i < self.size {
		a, b := i/_DEFAULT_NODE_CAP-1, i%_DEFAULT_NODE_CAP
		if a < len(self.tail) {
			return &self.tail[a][b]
		}
	}
	return nil
}

// NodeAtLive resolves the liveIdx-th existing element (0 <= liveIdx < liveCount)
// without moving chunked Node addresses. When no tombstones exist (size == liveCount),
// physical slot and live index coincide; otherwise unset slots are skipped.
func (self *linkedNodes) NodeAtLive(liveIdx int, liveCount int) (*Node, int) {
	if self == nil || liveIdx < 0 || liveIdx >= liveCount {
		return nil, -1
	}
	if self.size == liveCount {
		return self.At(liveIdx), liveIdx
	}
	for slot := 0; slot < self.size; slot++ {
		v := self.At(slot)
		if v.Exists() {
			if liveIdx == 0 {
				return v, slot
			}
			liveIdx--
		}
	}
	return nil, -1
}

// visibleSlots bounds a bulk read by the receiver's logical length, even
// when a shallow copy shares tombstones or a subsequently appended tail.
func (self *linkedNodes) visibleSlots(liveCount int) int {
	if self == nil {
		return 0
	}
	if liveCount >= self.size {
		return self.size
	}
	return self.visiblePrefixSlots(liveCount)
}

func (self *linkedNodes) visiblePrefixSlots(liveCount int) int {
	if liveCount == 0 {
		return 0
	}
	if _, slot := self.NodeAtLive(liveCount-1, liveCount); slot >= 0 {
		return slot + 1
	}
	return self.size
}

// UnsetLive marks the liveIdx-th existing element empty without moving sibling
// Node addresses and reports whether an element was removed.
func (self *linkedNodes) UnsetLive(liveIdx int, liveCount int) bool {
	node, _ := self.NodeAtLive(liveIdx, liveCount)
	if node == nil {
		return false
	}
	*node = Node{}
	return true
}

func (self *linkedNodes) MoveOne(source int, target int) {
	if source == target {
		return
	}
	if source < 0 || source >= self.size || target < 0 || target >= self.size {
		return
	}
	// reserve source
	n := *self.At(source)
	if source < target {
		// move every element (source,target] one step back
		for i := source; i < target; i++ {
			*self.At(i) = *self.At(i + 1)
		}
	} else {
		// move every element [target,source) one step forward
		for i := source; i > target; i-- {
			*self.At(i) = *self.At(i - 1)
		}
	}
	// set target
	*self.At(target) = n
}

func (self *linkedNodes) Pop() {
	if self == nil || self.size == 0 {
		return
	}
	self.Set(self.size-1, Node{})
	self.size--
}

func (self *linkedNodes) Push(v Node) {
	i := self.size
	if i < _DEFAULT_NODE_CAP {
		self.head[i] = v
		self.size = i + 1
		return
	}
	self.Set(i, v)
}

func (self *linkedNodes) Set(i int, v Node) {
	if i < _DEFAULT_NODE_CAP {
		self.head[i] = v
		if self.size <= i {
			self.size = i + 1
		}
		return
	}
	a, b := i/_DEFAULT_NODE_CAP-1, i%_DEFAULT_NODE_CAP
	if a < 0 {
		self.head[b] = v
	} else {
		self.growTailLength(a + 1)
		var n = &self.tail[a]
		if *n == nil {
			*n = new(nodeChunk)
		}
		(*n)[b] = v
	}
	if self.size <= i {
		self.size = i + 1
	}
}

func (self *linkedNodes) growTailLength(l int) {
	if l <= len(self.tail) {
		return
	}
	if self.tail == nil && l <= len(self.tailBuf) {
		self.tail = self.tailBuf[:l]
		return
	}
	c := cap(self.tail)
	for c < l {
		c += 1 + c>>_APPEND_GROW_SHIFT
	}
	if c == cap(self.tail) {
		self.tail = self.tail[:l]
		return
	}
	tmp := make([]*nodeChunk, l, c)
	copy(tmp, self.tail)
	self.tail = tmp
}

func (self *linkedNodes) ToSlice(con []Node) {
	if len(con) < self.size {
		return
	}
	i := (self.size - 1)
	a, b := i/_DEFAULT_NODE_CAP-1, i%_DEFAULT_NODE_CAP
	if a < 0 {
		copy(con, self.head[:b+1])
		return
	} else {
		copy(con, self.head[:])
		con = con[_DEFAULT_NODE_CAP:]
	}

	for i := 0; i < a; i++ {
		copy(con, self.tail[i][:])
		con = con[_DEFAULT_NODE_CAP:]
	}
	copy(con, self.tail[a][:b+1])
}

func (self *linkedNodes) FromSlice(con []Node) {
	self.size = len(con)
	i := self.size - 1
	a, b := i/_DEFAULT_NODE_CAP-1, i%_DEFAULT_NODE_CAP
	if a < 0 {
		copy(self.head[:b+1], con)
		return
	} else {
		copy(self.head[:], con)
		con = con[_DEFAULT_NODE_CAP:]
	}

	if cap(self.tail) <= a {
		c := (a + 1) + (a+1)>>_APPEND_GROW_SHIFT
		self.tail = make([]*nodeChunk, a+1, c)
	}
	self.tail = self.tail[:a+1]

	for i := 0; i < a; i++ {
		self.tail[i] = new(nodeChunk)
		copy(self.tail[i][:], con)
		con = con[_DEFAULT_NODE_CAP:]
	}

	self.tail[a] = new(nodeChunk)
	copy(self.tail[a][:b+1], con)
}

type pairChunk [_DEFAULT_NODE_CAP]Pair

const _L_TOMBSTONE = ^uint(0)

var tombstonePair = Pair{Value: Node{t: _V_NONE, l: _L_TOMBSTONE}}

func (self *Pair) isUnset() bool {
	return self.Value.loadt() == _V_NONE && self.Value.l == _L_TOMBSTONE
}

type linkedPairs struct {
	index   map[string]int
	head    pairChunk
	tail    []*pairChunk
	tailBuf [2]*pairChunk
	muBuf   [4]sync.RWMutex
	muUsed  int
	size    int
}

func (self *linkedPairs) allocMutex() *sync.RWMutex {
	if self.muUsed < len(self.muBuf) {
		m := &self.muBuf[self.muUsed]
		self.muUsed++
		return m
	}
	return new(sync.RWMutex)
}

func (self *linkedPairs) BuildIndex() {
	if self.index == nil {
		self.index = make(map[string]int, self.size)
	}
	n := self.size
	if n <= _DEFAULT_NODE_CAP {
		for i := 0; i < n; i++ {
			p := &self.head[i]
			if !p.isUnset() {
				self.index[p.Key] = i
			}
		}
		return
	}
	for i := 0; i < _DEFAULT_NODE_CAP; i++ {
		p := &self.head[i]
		if !p.isUnset() {
			self.index[p.Key] = i
		}
	}
	idx := _DEFAULT_NODE_CAP
	for _, chunk := range self.tail {
		limit := _DEFAULT_NODE_CAP
		if rem := n - idx; rem < limit {
			limit = rem
		}
		for j := 0; j < limit; j++ {
			p := &chunk[j]
			if !p.isUnset() {
				self.index[p.Key] = idx + j
			}
		}
		idx += limit
		if idx >= n {
			break
		}
	}
}

func (self *linkedPairs) Cap() int {
	if self == nil {
		return 0
	}
	return (len(self.tail) + 1) * _DEFAULT_NODE_CAP
}

func (self *linkedPairs) Len() int {
	if self == nil {
		return 0
	}
	return self.size
}

func (self *linkedPairs) At(i int) *Pair {
	if self == nil {
		return nil
	}
	if i >= 0 && i < _DEFAULT_NODE_CAP && i < self.size {
		return &self.head[i]
	} else if i >= _DEFAULT_NODE_CAP && i < self.size {
		a, b := i/_DEFAULT_NODE_CAP-1, i%_DEFAULT_NODE_CAP
		if a < len(self.tail) {
			return &self.tail[a][b]
		}
	}
	return nil
}

// PairAtLive resolves the liveIdx-th live object pair (0 <= liveIdx < liveCount)
// and returns both its stable chunked *Pair pointer and physical slot index.
// Physical slots [0, size) include tombstones; liveCount counts non-tombstoned pairs.
func (self *linkedPairs) PairAtLive(liveIdx int, liveCount int) (*Pair, int) {
	if self == nil || liveIdx < 0 || liveIdx >= liveCount {
		return nil, -1
	}
	if self.size == liveCount {
		return self.At(liveIdx), liveIdx
	}
	for slot := 0; slot < self.size; slot++ {
		v := self.At(slot)
		if v != nil && v.Value.Exists() {
			if liveIdx == 0 {
				return v, slot
			}
			liveIdx--
		}
	}
	return nil, -1
}

// visibleSlots bounds a bulk read by the receiver's logical length, even
// when a shallow copy shares tombstones or a subsequently appended tail.
func (self *linkedPairs) visibleSlots(liveCount int) int {
	if self == nil {
		return 0
	}
	if liveCount >= self.size {
		return self.size
	}
	return self.visiblePrefixSlots(liveCount)
}

func (self *linkedPairs) visiblePrefixSlots(liveCount int) int {
	if liveCount == 0 {
		return 0
	}
	if _, slot := self.PairAtLive(liveCount-1, liveCount); slot >= 0 {
		return slot + 1
	}
	return self.size
}

func (self *linkedPairs) Push(v Pair) {
	if self.index == nil && self.size < _DEFAULT_NODE_CAP {
		self.head[self.size] = v
		self.size++
		return
	}
	self.Set(self.size, v)
}

func (self *linkedPairs) push(key string, val Node) {
	i := self.size
	if self.index == nil && i < _DEFAULT_NODE_CAP {
		self.head[i] = Pair{Key: key, Value: val}
		self.size = i + 1
		return
	}
	self.Set(i, Pair{Key: key, Value: val})
}

func (self *linkedPairs) Pop() {
	if self == nil || self.size == 0 {
		return
	}
	self.Unset(self.size - 1)
	self.size--
}

// Unset replaces physical slot i with a tombstone without moving chunked Node
// addresses, repairs the key index for duplicate keys, and reports whether slot
// i previously held a live pair.
func (self *linkedPairs) Unset(i int) bool {
	if self == nil {
		return false
	}
	p := self.At(i)
	if p == nil || p.isUnset() {
		return false
	}
	key := p.Key
	*p = tombstonePair
	if self.index != nil {
		self.reindexKey(key)
	}
	return true
}

// UnsetLive tombstones the liveIdx-th non-tombstoned pair (0 <= liveIdx < liveCount)
// via the single Unset entry point so Node never mutates tombstones or indexes directly.
func (self *linkedPairs) UnsetLive(liveIdx int, liveCount int) bool {
	_, slot := self.PairAtLive(liveIdx, liveCount)
	if slot < 0 {
		return false
	}
	return self.Unset(slot)
}

// Replace writes v into physical slot i while keeping self.index consistent
// if slot i previously held a live pair with a different key.
func (self *linkedPairs) Replace(i int, v Pair) {
	var prevKey string
	hadPrev := false
	if self.index != nil && i >= 0 && i < self.size {
		if old := self.At(i); old != nil && !old.isUnset() && old.Key != v.Key {
			prevKey, hadPrev = old.Key, true
		}
	}
	self.set(i, v)
	if self.index != nil {
		if !v.isUnset() {
			if cur, ok := self.index[v.Key]; !ok || i >= cur {
				self.index[v.Key] = i
			}
		}
		if hadPrev {
			self.reindexKey(prevKey)
		}
	}
}

// reindexKey repairs the index entry for key after a pair with that key was
// replaced by a tombstone. Objects may contain duplicate keys and Get trusts
// the index on a miss, so dropping the entry outright would hide a remaining
// live duplicate; instead re-point it to the last live pair with that key
// (matching BuildIndex) or delete it when none is left.
func (self *linkedPairs) reindexKey(key string) {
	if self.index == nil {
		return
	}
	if j, ok := self.index[key]; ok {
		if p := self.At(j); p != nil && p.Key == key && !p.isUnset() {
			return
		}
	}
	delete(self.index, key)
	for j := self.size - 1; j >= 0; j-- {
		if p := self.At(j); p != nil && p.Key == key && !p.isUnset() {
			self.index[key] = j
			return
		}
	}
}

func (self *linkedPairs) Set(i int, v Pair) {
	self.Replace(i, v)
}

func (self *linkedPairs) set(i int, v Pair) {
	if i < _DEFAULT_NODE_CAP {
		self.head[i] = v
		if self.size <= i {
			self.size = i + 1
		}
		return
	}
	a, b := i/_DEFAULT_NODE_CAP-1, i%_DEFAULT_NODE_CAP
	if a < 0 {
		self.head[b] = v
	} else {
		self.growTailLength(a + 1)
		var n = &self.tail[a]
		if *n == nil {
			*n = new(pairChunk)
		}
		(*n)[b] = v
	}
	if self.size <= i {
		self.size = i + 1
	}
}

func (self *linkedPairs) growTailLength(l int) {
	if l <= len(self.tail) {
		return
	}
	if self.tail == nil && l <= len(self.tailBuf) {
		self.tail = self.tailBuf[:l]
		return
	}
	c := cap(self.tail)
	for c < l {
		c += 1 + c>>_APPEND_GROW_SHIFT
	}
	if c == cap(self.tail) {
		self.tail = self.tail[:l]
		return
	}
	tmp := make([]*pairChunk, l, c)
	copy(tmp, self.tail)
	self.tail = tmp
}

// linear search
func (self *linkedPairs) Get(key string) (*Pair, int) {
	if self.index != nil {
		// fast-path
		i, ok := self.index[key]
		if ok {
			n := self.At(i)
			if n != nil && n.Key == key && !n.isUnset() {
				return n, i
			}
			// fallback
			goto linear_search
		} else {
			return nil, -1
		}
	}
linear_search:
	if self.size <= _DEFAULT_NODE_CAP {
		for i := 0; i < self.size; i++ {
			if n := &self.head[i]; n.Key == key && !n.isUnset() {
				return n, i
			}
		}
		return nil, -1
	}
	for i := 0; i < _DEFAULT_NODE_CAP; i++ {
		if n := &self.head[i]; n.Key == key && !n.isUnset() {
			return n, i
		}
	}
	rem := self.size - _DEFAULT_NODE_CAP
	for cIdx, chunk := range self.tail {
		limit := _DEFAULT_NODE_CAP
		if rem < limit {
			limit = rem
		}
		for j := 0; j < limit; j++ {
			if n := &chunk[j]; n.Key == key && !n.isUnset() {
				return n, (cIdx+1)*_DEFAULT_NODE_CAP + j
			}
		}
		rem -= limit
		if rem <= 0 {
			break
		}
	}
	return nil, -1
}

func (self *linkedPairs) ToSlice(con []Pair) {
	if len(con) < self.size {
		return
	}
	i := self.size - 1
	a, b := i/_DEFAULT_NODE_CAP-1, i%_DEFAULT_NODE_CAP

	if a < 0 {
		copy(con, self.head[:b+1])
		return
	} else {
		copy(con, self.head[:])
		con = con[_DEFAULT_NODE_CAP:]
	}

	for i := 0; i < a; i++ {
		copy(con, self.tail[i][:])
		con = con[_DEFAULT_NODE_CAP:]
	}
	copy(con, self.tail[a][:b+1])
}

func (self *linkedPairs) ToMap(con map[string]Node) {
	n := self.size
	if n <= _DEFAULT_NODE_CAP {
		for i := 0; i < n; i++ {
			p := &self.head[i]
			if !p.isUnset() {
				con[p.Key] = p.Value
			}
		}
		return
	}
	for i := 0; i < _DEFAULT_NODE_CAP; i++ {
		p := &self.head[i]
		if !p.isUnset() {
			con[p.Key] = p.Value
		}
	}
	rem := n - _DEFAULT_NODE_CAP
	for _, chunk := range self.tail {
		limit := _DEFAULT_NODE_CAP
		if rem < limit {
			limit = rem
		}
		for j := 0; j < limit; j++ {
			p := &chunk[j]
			if !p.isUnset() {
				con[p.Key] = p.Value
			}
		}
		rem -= limit
		if rem <= 0 {
			break
		}
	}
}

func (self *linkedPairs) copyPairs(to []Pair, from []Pair, base int, l int) {
	copy(to, from)
	if self.index != nil {
		for i := 0; i < l; i++ {
			if !from[i].isUnset() {
				self.index[from[i].Key] = base + i
			}
		}
	}
}

func (self *linkedPairs) FromSlice(con []Pair) {
	self.size = len(con)
	if self.size == 0 {
		return
	}
	i := self.size - 1
	a, b := i/_DEFAULT_NODE_CAP-1, i%_DEFAULT_NODE_CAP
	if a < 0 {
		self.copyPairs(self.head[:b+1], con, 0, b+1)
		return
	} else {
		self.copyPairs(self.head[:], con, 0, len(self.head))
		con = con[_DEFAULT_NODE_CAP:]
	}

	if cap(self.tail) <= a {
		c := (a + 1) + (a+1)>>_APPEND_GROW_SHIFT
		self.tail = make([]*pairChunk, a+1, c)
	}
	self.tail = self.tail[:a+1]

	for i := 0; i < a; i++ {
		self.tail[i] = new(pairChunk)
		self.copyPairs(self.tail[i][:], con, (i+1)*_DEFAULT_NODE_CAP, len(self.tail[i]))
		con = con[_DEFAULT_NODE_CAP:]
	}

	self.tail[a] = new(pairChunk)
	self.copyPairs(self.tail[a][:b+1], con, (a+1)*_DEFAULT_NODE_CAP, b+1)
}

func (self *linkedPairs) Less(i, j int) bool {
	return lessFrom(self.At(i).Key, self.At(j).Key, 0)
}

func (self *linkedPairs) Swap(i, j int) {
	a, b := self.At(i), self.At(j)
	*a, *b = *b, *a
}

func (self *linkedPairs) Sort() {
	sort.Stable(self)
	if self.index != nil {
		for k := range self.index {
			delete(self.index, k)
		}
		self.BuildIndex()
	}
}

// Compare two strings from the pos d.
func lessFrom(a, b string, d int) bool {
	l := len(a)
	if l > len(b) {
		l = len(b)
	}
	for i := d; i < l; i++ {
		if a[i] == b[i] {
			continue
		}
		return a[i] < b[i]
	}
	return len(a) < len(b)
}

type parseObjectStack struct {
	parser Parser
	v      linkedPairs
}

type parseArrayStack struct {
	parser Parser
	v      linkedNodes
}

func newLazyArray(p *Parser) Node {
	s := new(parseArrayStack)
	s.parser = *p
	return Node{
		t: _V_ARRAY_LAZY,
		p: unsafe.Pointer(s),
	}
}

func newLazyObject(p *Parser) Node {
	s := new(parseObjectStack)
	s.parser = *p
	return Node{
		t: _V_OBJECT_LAZY,
		p: unsafe.Pointer(s),
	}
}

func (self *Node) getParserAndArrayStack() (*Parser, *parseArrayStack) {
	stack := (*parseArrayStack)(self.p)
	return &stack.parser, stack
}

func (self *Node) getParserAndObjectStack() (*Parser, *parseObjectStack) {
	stack := (*parseObjectStack)(self.p)
	return &stack.parser, stack
}
