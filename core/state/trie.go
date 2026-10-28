package state

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"

	"chainRWA/core/storage"
	"chainRWA/core/types"
)

// Trie node identifiers for serialization
const (
	nodeTypeLeaf      byte = 0x01
	nodeTypeExtension byte = 0x02
	nodeTypeBranch    byte = 0x03
)

// trieNode is the interface implemented by all in-memory trie nodes.
type trieNode interface {
	hash(store storage.KeyValueStore) (types.Hash, error)
	commit(store storage.KeyValueStore) error
	isDirty() bool
}

// leafNode represents a terminal path in the trie holding a key-value mapping.
type leafNode struct {
	Key        []byte // nibbles
	Value      []byte
	cachedHash types.Hash
	dirty      bool
}

func (n *leafNode) isDirty() bool { return n.dirty }

// extensionNode represents a shared nibble prefix pointing to a single child.
type extensionNode struct {
	Key        []byte // nibbles
	Child      trieNode
	cachedHash types.Hash
	dirty      bool
}

func (n *extensionNode) isDirty() bool { return n.dirty }

// branchNode has up to 16 nibble children and an optional terminal value.
type branchNode struct {
	Children   [16]trieNode
	Value      []byte
	cachedHash types.Hash
	dirty      bool
}

func (n *branchNode) isDirty() bool { return n.dirty }

// hashNode is a stub holding the 32-byte digest of a persisted node yet to be loaded.
type hashNode struct {
	Hash types.Hash
}

func (n *hashNode) isDirty() bool { return false }
func (n *hashNode) hash(store storage.KeyValueStore) (types.Hash, error) {
	return n.Hash, nil
}
func (n *hashNode) commit(store storage.KeyValueStore) error {
	return nil
}

// Trie is an authenticated Merkle Patricia Trie providing cryptographically verifiable key-value storage.
type Trie struct {
	root  trieNode
	store storage.KeyValueStore
}

// NewTrie creates or loads a Merkle Patricia Trie given a root hash and a backing store.
func NewTrie(root types.Hash, store storage.KeyValueStore) (*Trie, error) {
	t := &Trie{store: store}
	if !root.IsZero() {
		t.root = &hashNode{Hash: root}
	}
	return t, nil
}

// toNibbles converts raw bytes into a slice of 4-bit nibbles.
func toNibbles(key []byte) []byte {
	nibbles := make([]byte, len(key)*2)
	for i, b := range key {
		nibbles[i*2] = b >> 4
		nibbles[i*2+1] = b & 0x0f
	}
	return nibbles
}

// commonPrefix returns the length of the matching prefix between two nibble slices.
func commonPrefix(a, b []byte) int {
	minLen := len(a)
	if len(b) < minLen {
		minLen = len(b)
	}
	for i := 0; i < minLen; i++ {
		if a[i] != b[i] {
			return i
		}
	}
	return minLen
}

// resolve loads a node from the store if it is currently represented as a hashNode stub.
func (t *Trie) resolve(n trieNode) (trieNode, error) {
	hn, ok := n.(*hashNode)
	if !ok {
		return n, nil
	}
	if t.store == nil {
		return nil, errors.New("cannot resolve hashNode: store is nil")
	}

	data, err := t.store.Get(hn.Hash[:])
	if err != nil {
		return nil, fmt.Errorf("failed to resolve node %s: %w", hn.Hash.Hex(), err)
	}

	decoded, err := decodeNode(data)
	if err != nil {
		return nil, fmt.Errorf("failed to decode node %s: %w", hn.Hash.Hex(), err)
	}
	return decoded, nil
}

// Get retrieves the value associated with key. Returns storage.ErrNotFound if not present.
func (t *Trie) Get(key []byte) ([]byte, error) {
	if t.root == nil {
		return nil, storage.ErrNotFound
	}
	nibbles := toNibbles(key)
	return t.get(t.root, nibbles)
}

func (t *Trie) get(n trieNode, key []byte) ([]byte, error) {
	curr, err := t.resolve(n)
	if err != nil {
		return nil, err
	}
	if curr == nil {
		return nil, storage.ErrNotFound
	}

	switch node := curr.(type) {
	case *leafNode:
		if bytes.Equal(node.Key, key) {
			res := make([]byte, len(node.Value))
			copy(res, node.Value)
			return res, nil
		}
		return nil, storage.ErrNotFound

	case *extensionNode:
		matchLen := commonPrefix(node.Key, key)
		if matchLen == len(node.Key) {
			return t.get(node.Child, key[matchLen:])
		}
		return nil, storage.ErrNotFound

	case *branchNode:
		if len(key) == 0 {
			if node.Value != nil {
				res := make([]byte, len(node.Value))
				copy(res, node.Value)
				return res, nil
			}
			return nil, storage.ErrNotFound
		}
		child := node.Children[key[0]]
		if child == nil {
			return nil, storage.ErrNotFound
		}
		return t.get(child, key[1:])

	default:
		return nil, fmt.Errorf("unknown node type: %T", n)
	}
}

// Update inserts or updates the value mapped to key.
func (t *Trie) Update(key []byte, value []byte) error {
	nibbles := toNibbles(key)
	valCopy := make([]byte, len(value))
	copy(valCopy, value)

	if t.root == nil {
		t.root = &leafNode{
			Key:   nibbles,
			Value: valCopy,
			dirty: true,
		}
		return nil
	}

	newRoot, err := t.insert(t.root, nibbles, valCopy)
	if err != nil {
		return err
	}
	t.root = newRoot
	return nil
}

func (t *Trie) insert(n trieNode, key []byte, value []byte) (trieNode, error) {
	curr, err := t.resolve(n)
	if err != nil {
		return nil, err
	}

	switch node := curr.(type) {
	case *leafNode:
		matchLen := commonPrefix(node.Key, key)

		// Exact key match -> update leaf value
		if matchLen == len(node.Key) && matchLen == len(key) {
			return &leafNode{
				Key:   node.Key,
				Value: value,
				dirty: true,
			}, nil
		}

		branch := &branchNode{dirty: true}

		// Attach old leaf
		if matchLen == len(node.Key) {
			branch.Value = node.Value
		} else {
			branch.Children[node.Key[matchLen]] = &leafNode{
				Key:   node.Key[matchLen+1:],
				Value: node.Value,
				dirty: true,
			}
		}

		// Attach new leaf
		if matchLen == len(key) {
			branch.Value = value
		} else {
			branch.Children[key[matchLen]] = &leafNode{
				Key:   key[matchLen+1:],
				Value: value,
				dirty: true,
			}
		}

		// If there is a shared prefix, place an extension node above the branch
		if matchLen > 0 {
			return &extensionNode{
				Key:   key[:matchLen],
				Child: branch,
				dirty: true,
			}, nil
		}
		return branch, nil

	case *extensionNode:
		matchLen := commonPrefix(node.Key, key)

		// Full extension match -> recurse into child
		if matchLen == len(node.Key) {
			newChild, err := t.insert(node.Child, key[matchLen:], value)
			if err != nil {
				return nil, err
			}
			return &extensionNode{
				Key:   node.Key,
				Child: newChild,
				dirty: true,
			}, nil
		}

		// Partial extension match -> split extension into branch
		branch := &branchNode{dirty: true}

		// Attach remaining original extension/child
		if matchLen+1 == len(node.Key) {
			branch.Children[node.Key[matchLen]] = node.Child
		} else {
			branch.Children[node.Key[matchLen]] = &extensionNode{
				Key:   node.Key[matchLen+1:],
				Child: node.Child,
				dirty: true,
			}
		}

		// Attach new leaf
		if matchLen == len(key) {
			branch.Value = value
		} else {
			branch.Children[key[matchLen]] = &leafNode{
				Key:   key[matchLen+1:],
				Value: value,
				dirty: true,
			}
		}

		if matchLen > 0 {
			return &extensionNode{
				Key:   key[:matchLen],
				Child: branch,
				dirty: true,
			}, nil
		}
		return branch, nil

	case *branchNode:
		if len(key) == 0 {
			return &branchNode{
				Children: node.Children,
				Value:    value,
				dirty:    true,
			}, nil
		}

		idx := key[0]
		var newChild trieNode
		if node.Children[idx] == nil {
			newChild = &leafNode{
				Key:   key[1:],
				Value: value,
				dirty: true,
			}
		} else {
			var err error
			newChild, err = t.insert(node.Children[idx], key[1:], value)
			if err != nil {
				return nil, err
			}
		}

		newBranch := &branchNode{
			Children: node.Children,
			Value:    node.Value,
			dirty:    true,
		}
		newBranch.Children[idx] = newChild
		return newBranch, nil

	default:
		return nil, fmt.Errorf("unexpected node type in insert: %T", n)
	}
}

// Delete removes key from the trie.
func (t *Trie) Delete(key []byte) error {
	if t.root == nil {
		return nil
	}
	nibbles := toNibbles(key)
	newRoot, err := t.delete(t.root, nibbles)
	if err != nil {
		if errors.Is(err, storage.ErrNotFound) {
			return nil
		}
		return err
	}
	t.root = newRoot
	return nil
}

func (t *Trie) delete(n trieNode, key []byte) (trieNode, error) {
	curr, err := t.resolve(n)
	if err != nil {
		return nil, err
	}
	if curr == nil {
		return nil, storage.ErrNotFound
	}

	switch node := curr.(type) {
	case *leafNode:
		if bytes.Equal(node.Key, key) {
			return nil, nil // Delete this leaf
		}
		return node, storage.ErrNotFound

	case *extensionNode:
		matchLen := commonPrefix(node.Key, key)
		if matchLen == len(node.Key) {
			newChild, err := t.delete(node.Child, key[matchLen:])
			if err != nil {
				return nil, err
			}
			if newChild == nil {
				return nil, nil
			}
			// If child resolved to a leaf, merge extension with leaf
			resolvedChild, err := t.resolve(newChild)
			if err != nil {
				return nil, err
			}
			if leaf, ok := resolvedChild.(*leafNode); ok {
				var mergedKey []byte
				mergedKey = append(mergedKey, node.Key...)
				mergedKey = append(mergedKey, leaf.Key...)
				return &leafNode{
					Key:   mergedKey,
					Value: leaf.Value,
					dirty: true,
				}, nil
			}
			return &extensionNode{
				Key:   node.Key,
				Child: newChild,
				dirty: true,
			}, nil
		}
		return node, storage.ErrNotFound

	case *branchNode:
		newBranch := &branchNode{
			Children: node.Children,
			Value:    node.Value,
			dirty:    true,
		}

		if len(key) == 0 {
			newBranch.Value = nil
		} else {
			idx := key[0]
			if node.Children[idx] == nil {
				return node, storage.ErrNotFound
			}
			newChild, err := t.delete(node.Children[idx], key[1:])
			if err != nil {
				return nil, err
			}
			newBranch.Children[idx] = newChild
		}

		// Count remaining children and value
		var nonNilCount int
		var lastIdx int
		for i, child := range newBranch.Children {
			if child != nil {
				nonNilCount++
				lastIdx = i
			}
		}

		if nonNilCount == 0 && newBranch.Value == nil {
			return nil, nil
		}

		// If only 1 child and no value, compress branch into extension or leaf
		if nonNilCount == 1 && newBranch.Value == nil {
			singleChild, err := t.resolve(newBranch.Children[lastIdx])
			if err != nil {
				return nil, err
			}
			if leaf, ok := singleChild.(*leafNode); ok {
				var merged []byte
				merged = append(merged, byte(lastIdx))
				merged = append(merged, leaf.Key...)
				return &leafNode{
					Key:   merged,
					Value: leaf.Value,
					dirty: true,
				}, nil
			}
			if ext, ok := singleChild.(*extensionNode); ok {
				var merged []byte
				merged = append(merged, byte(lastIdx))
				merged = append(merged, ext.Key...)
				return &extensionNode{
					Key:   merged,
					Child: ext.Child,
					dirty: true,
				}, nil
			}
			return &extensionNode{
				Key:   []byte{byte(lastIdx)},
				Child: newBranch.Children[lastIdx],
				dirty: true,
			}, nil
		}

		return newBranch, nil

	default:
		return nil, fmt.Errorf("unexpected node type in delete: %T", n)
	}
}

// Hash returns the 32-byte cryptographic root hash summarizing the entire state tree.
func (t *Trie) Hash() types.Hash {
	if t.root == nil {
		return types.ZeroHash
	}
	h, err := t.root.hash(t.store)
	if err != nil {
		return types.ZeroHash
	}
	return h
}

// Commit recursively flushes all dirty trie nodes to the KeyValueStore.
func (t *Trie) Commit(store storage.KeyValueStore) error {
	if t.root == nil {
		return nil
	}
	if err := t.root.commit(store); err != nil {
		return err
	}
	t.store = store
	return nil
}

// --- Node Serialization & Hashing Implementations ---

func (n *leafNode) hash(store storage.KeyValueStore) (types.Hash, error) {
	if !n.dirty && !n.cachedHash.IsZero() {
		return n.cachedHash, nil
	}
	data, err := encodeLeafNode(n)
	if err != nil {
		return types.ZeroHash, err
	}
	n.cachedHash = sha256.Sum256(data)
	return n.cachedHash, nil
}

func (n *leafNode) commit(store storage.KeyValueStore) error {
	if !n.dirty {
		return nil
	}
	h, err := n.hash(store)
	if err != nil {
		return err
	}
	data, err := encodeLeafNode(n)
	if err != nil {
		return err
	}
	if err := store.Put(h[:], data); err != nil {
		return err
	}
	n.dirty = false
	return nil
}

func (n *extensionNode) hash(store storage.KeyValueStore) (types.Hash, error) {
	if !n.dirty && !n.cachedHash.IsZero() {
		return n.cachedHash, nil
	}
	childHash, err := n.Child.hash(store)
	if err != nil {
		return types.ZeroHash, err
	}
	data, err := encodeExtensionNode(n.Key, childHash)
	if err != nil {
		return types.ZeroHash, err
	}
	n.cachedHash = sha256.Sum256(data)
	return n.cachedHash, nil
}

func (n *extensionNode) commit(store storage.KeyValueStore) error {
	if !n.dirty {
		return nil
	}
	if err := n.Child.commit(store); err != nil {
		return err
	}
	h, err := n.hash(store)
	if err != nil {
		return err
	}
	childHash, err := n.Child.hash(store)
	if err != nil {
		return err
	}
	data, err := encodeExtensionNode(n.Key, childHash)
	if err != nil {
		return err
	}
	if err := store.Put(h[:], data); err != nil {
		return err
	}
	n.dirty = false
	return nil
}

func (n *branchNode) hash(store storage.KeyValueStore) (types.Hash, error) {
	if !n.dirty && !n.cachedHash.IsZero() {
		return n.cachedHash, nil
	}
	var childHashes [16]types.Hash
	var hasChild [16]bool

	for i, child := range n.Children {
		if child != nil {
			ch, err := child.hash(store)
			if err != nil {
				return types.ZeroHash, err
			}
			childHashes[i] = ch
			hasChild[i] = true
		}
	}

	data, err := encodeBranchNode(childHashes, hasChild, n.Value)
	if err != nil {
		return types.ZeroHash, err
	}
	n.cachedHash = sha256.Sum256(data)
	return n.cachedHash, nil
}

func (n *branchNode) commit(store storage.KeyValueStore) error {
	if !n.dirty {
		return nil
	}
	for _, child := range n.Children {
		if child != nil {
			if err := child.commit(store); err != nil {
				return err
			}
		}
	}

	h, err := n.hash(store)
	if err != nil {
		return err
	}

	var childHashes [16]types.Hash
	var hasChild [16]bool
	for i, child := range n.Children {
		if child != nil {
			ch, err := child.hash(store)
			if err != nil {
				return err
			}
			childHashes[i] = ch
			hasChild[i] = true
		}
	}

	data, err := encodeBranchNode(childHashes, hasChild, n.Value)
	if err != nil {
		return err
	}
	if err := store.Put(h[:], data); err != nil {
		return err
	}
	n.dirty = false
	return nil
}

// --- Canonical Binary Encoding / Decoding of Trie Nodes ---

func encodeLeafNode(n *leafNode) ([]byte, error) {
	buf := new(bytes.Buffer)
	buf.WriteByte(nodeTypeLeaf)

	var keyLen [2]byte
	binary.BigEndian.PutUint16(keyLen[:], uint16(len(n.Key)))
	buf.Write(keyLen[:])
	buf.Write(n.Key)

	var valLen [4]byte
	binary.BigEndian.PutUint32(valLen[:], uint32(len(n.Value)))
	buf.Write(valLen[:])
	buf.Write(n.Value)

	return buf.Bytes(), nil
}

func encodeExtensionNode(key []byte, childHash types.Hash) ([]byte, error) {
	buf := new(bytes.Buffer)
	buf.WriteByte(nodeTypeExtension)

	var keyLen [2]byte
	binary.BigEndian.PutUint16(keyLen[:], uint16(len(key)))
	buf.Write(keyLen[:])
	buf.Write(key)

	buf.Write(childHash[:])
	return buf.Bytes(), nil
}

func encodeBranchNode(childHashes [16]types.Hash, hasChild [16]bool, value []byte) ([]byte, error) {
	buf := new(bytes.Buffer)
	buf.WriteByte(nodeTypeBranch)

	for i := 0; i < 16; i++ {
		if hasChild[i] {
			buf.WriteByte(0x01)
			buf.Write(childHashes[i][:])
		} else {
			buf.WriteByte(0x00)
		}
	}

	var valLen [4]byte
	binary.BigEndian.PutUint32(valLen[:], uint32(len(value)))
	buf.Write(valLen[:])
	buf.Write(value)

	return buf.Bytes(), nil
}

func decodeNode(data []byte) (trieNode, error) {
	if len(data) < 1 {
		return nil, errors.New("cannot decode empty node data")
	}

	switch data[0] {
	case nodeTypeLeaf:
		if len(data) < 1+2 {
			return nil, errors.New("leaf node data truncated")
		}
		keyLen := binary.BigEndian.Uint16(data[1:3])
		offset := 3
		if len(data) < offset+int(keyLen)+4 {
			return nil, errors.New("leaf node key data truncated")
		}
		key := make([]byte, keyLen)
		copy(key, data[offset:offset+int(keyLen)])
		offset += int(keyLen)

		valLen := binary.BigEndian.Uint32(data[offset : offset+4])
		offset += 4
		if len(data) < offset+int(valLen) {
			return nil, errors.New("leaf node value data truncated")
		}
		val := make([]byte, valLen)
		copy(val, data[offset:offset+int(valLen)])

		cachedHash := sha256.Sum256(data)
		return &leafNode{
			Key:        key,
			Value:      val,
			cachedHash: cachedHash,
			dirty:      false,
		}, nil

	case nodeTypeExtension:
		if len(data) < 1+2 {
			return nil, errors.New("extension node data truncated")
		}
		keyLen := binary.BigEndian.Uint16(data[1:3])
		offset := 3
		if len(data) < offset+int(keyLen)+32 {
			return nil, errors.New("extension node key/hash truncated")
		}
		key := make([]byte, keyLen)
		copy(key, data[offset:offset+int(keyLen)])
		offset += int(keyLen)

		var childHash types.Hash
		copy(childHash[:], data[offset:offset+32])

		cachedHash := sha256.Sum256(data)
		return &extensionNode{
			Key:        key,
			Child:      &hashNode{Hash: childHash},
			cachedHash: cachedHash,
			dirty:      false,
		}, nil

	case nodeTypeBranch:
		offset := 1
		var branch branchNode
		for i := 0; i < 16; i++ {
			if offset >= len(data) {
				return nil, errors.New("branch node data truncated in child flags")
			}
			flag := data[offset]
			offset++
			if flag == 0x01 {
				if len(data) < offset+32 {
					return nil, errors.New("branch child hash truncated")
				}
				var ch types.Hash
				copy(ch[:], data[offset:offset+32])
				branch.Children[i] = &hashNode{Hash: ch}
				offset += 32
			}
		}

		if len(data) < offset+4 {
			return nil, errors.New("branch value length truncated")
		}
		valLen := binary.BigEndian.Uint32(data[offset : offset+4])
		offset += 4
		if valLen > 0 {
			if len(data) < offset+int(valLen) {
				return nil, errors.New("branch value bytes truncated")
			}
			branch.Value = make([]byte, valLen)
			copy(branch.Value, data[offset:offset+int(valLen)])
		}

		branch.cachedHash = sha256.Sum256(data)
		branch.dirty = false
		return &branch, nil

	default:
		return nil, fmt.Errorf("invalid node type marker: 0x%02x", data[0])
	}
}
