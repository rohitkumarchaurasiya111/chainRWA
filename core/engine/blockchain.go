package engine

import (
	"errors"
	"fmt"
	"sort"
	"sync"

	"chainRWA/core/consensus"
	"chainRWA/core/mempool"
	"chainRWA/core/state"
	"chainRWA/core/types"
	"chainRWA/core/vm"
)

// Blockchain manages chain progression, block execution, state commitment, and finality.
type Blockchain struct {
	mu           sync.RWMutex
	stateDB      *state.StateDB
	txPool       *mempool.TxPool
	blocks       []*types.Block
	byHash       map[types.Hash]*types.Block
	certificates map[types.Hash]*consensus.CommitCertificate
}

// NewBlockchain initializes the ledger with a verified Genesis block.
func NewBlockchain(genesis *types.Block, stateDB *state.StateDB, txPool *mempool.TxPool) (*Blockchain, error) {
	if genesis == nil {
		return nil, errors.New("genesis block cannot be nil")
	}

	bc := &Blockchain{
		stateDB:      stateDB,
		txPool:       txPool,
		blocks:       make([]*types.Block, 0),
		byHash:       make(map[types.Hash]*types.Block),
		certificates: make(map[types.Hash]*consensus.CommitCertificate),
	}

	genesisHash := genesis.Hash()
	bc.blocks = append(bc.blocks, genesis)
	bc.byHash[genesisHash] = genesis

	return bc, nil
}

// CurrentBlock returns the latest finalized block in the chain.
func (bc *Blockchain) CurrentBlock() *types.Block {
	bc.mu.RLock()
	defer bc.mu.RUnlock()
	return bc.blocks[len(bc.blocks)-1]
}

// CurrentHeader returns the latest block header.
func (bc *Blockchain) CurrentHeader() *types.Header {
	bc.mu.RLock()
	defer bc.mu.RUnlock()
	return bc.blocks[len(bc.blocks)-1].Header
}

// Height returns the current block height of the chain.
func (bc *Blockchain) Height() uint64 {
	bc.mu.RLock()
	defer bc.mu.RUnlock()
	return uint64(len(bc.blocks) - 1)
}

// GetBlockByHash retrieves a block by its cryptographic hash.
func (bc *Blockchain) GetBlockByHash(h types.Hash) *types.Block {
	bc.mu.RLock()
	defer bc.mu.RUnlock()
	return bc.byHash[h]
}

// GetBlockByNumber retrieves a block by its height/number.
func (bc *Blockchain) GetBlockByNumber(number uint64) *types.Block {
	bc.mu.RLock()
	defer bc.mu.RUnlock()
	if number >= uint64(len(bc.blocks)) {
		return nil
	}
	return bc.blocks[number]
}

// GetCommitCertificate retrieves the finality certificate for a committed block.
func (bc *Blockchain) GetCommitCertificate(h types.Hash) *consensus.CommitCertificate {
	bc.mu.RLock()
	defer bc.mu.RUnlock()
	return bc.certificates[h]
}

// StateDB returns the active world state database.
func (bc *Blockchain) StateDB() *state.StateDB {
	bc.mu.RLock()
	defer bc.mu.RUnlock()
	return bc.stateDB
}

// ExecuteTransactions runs a slice of transactions against a stateDB instance, returning the resulting StateRoot.
func ExecuteTransactions(txs []*types.Transaction, stateDB *state.StateDB, header *types.Header) (types.Hash, []*vm.ExecutionResult, error) {
	adapter := vm.NewStateDBAdapter(stateDB)
	results := make([]*vm.ExecutionResult, 0, len(txs))

	for i, tx := range txs {
		sender, err := tx.Sender()
		if err != nil {
			return types.ZeroHash, nil, fmt.Errorf("transaction %d has invalid sender signature: %w", i, err)
		}

		res, err := vm.ApplyTransaction(sender, tx, header, adapter)
		if err != nil {
			return types.ZeroHash, nil, fmt.Errorf("transaction %d execution failure: %w", i, err)
		}
		results = append(results, res)
	}

	stateRoot := stateDB.IntermediateRoot()
	return stateRoot, results, nil
}

// VerifyAndExecute implements the consensus.BlockExecutor interface.
// Non-leaders execute the block locally to independently compute and verify the StateRoot before casting a PREVOTE.
func (bc *Blockchain) VerifyAndExecute(block *types.Block) (types.Hash, error) {
	bc.mu.RLock()
	defer bc.mu.RUnlock()

	head := bc.blocks[len(bc.blocks)-1]
	if block.Header.ParentHash != head.Hash() {
		return types.ZeroHash, fmt.Errorf("parent hash mismatch: expected %s, got %s",
			head.Hash().Hex(), block.Header.ParentHash.Hex())
	}
	if block.Header.Number != head.Header.Number+1 {
		return types.ZeroHash, fmt.Errorf("block height mismatch: expected %d, got %d",
			head.Header.Number+1, block.Header.Number)
	}

	// Create a sandbox StateDB on the head's state root
	sandboxState, err := state.New(head.Header.StateRoot, bc.stateDB.Store())
	if err != nil {
		return types.ZeroHash, fmt.Errorf("failed to create sandbox state: %w", err)
	}

	computedRoot, _, err := ExecuteTransactions(block.Transactions, sandboxState, block.Header)
	if err != nil {
		return types.ZeroHash, fmt.Errorf("sandbox block execution failed: %w", err)
	}

	return computedRoot, nil
}

// SortTransactionsForExecution orders transactions for valid block execution:
// transactions from the same sender are ordered strictly by nonce ascending,
// while prioritizing transactions across senders by gas price.
func SortTransactionsForExecution(txs []*types.Transaction) []*types.Transaction {
	if len(txs) <= 1 {
		return txs
	}
	senderQueues := make(map[types.Address][]*types.Transaction)
	for _, tx := range txs {
		sender, err := tx.Sender()
		if err != nil {
			continue
		}
		senderQueues[sender] = append(senderQueues[sender], tx)
	}

	for sender := range senderQueues {
		sort.Slice(senderQueues[sender], func(i, j int) bool {
			return senderQueues[sender][i].Nonce < senderQueues[sender][j].Nonce
		})
	}

	result := make([]*types.Transaction, 0, len(txs))
	for len(senderQueues) > 0 {
		var bestSender types.Address
		var bestTx *types.Transaction

		for sender, queue := range senderQueues {
			if len(queue) == 0 {
				continue
			}
			head := queue[0]
			if bestTx == nil || head.GasPrice.Cmp(bestTx.GasPrice) > 0 {
				bestTx = head
				bestSender = sender
			}
		}

		if bestTx == nil {
			break
		}

		result = append(result, bestTx)
		senderQueues[bestSender] = senderQueues[bestSender][1:]
		if len(senderQueues[bestSender]) == 0 {
			delete(senderQueues, bestSender)
		}
	}
	return result
}

// ProposeBlock builds and signs a candidate block from pending mempool transactions.
func (bc *Blockchain) ProposeBlock(txs []*types.Transaction, timestamp uint64) (*types.Block, error) {
	bc.mu.Lock()
	defer bc.mu.Unlock()

	orderedTxs := SortTransactionsForExecution(txs)

	head := bc.blocks[len(bc.blocks)-1]
	candidateHeader := &types.Header{
		ParentHash: head.Hash(),
		Number:     head.Header.Number + 1,
		Timestamp:  timestamp,
		TxRoot:     types.ComputeTxRoot(orderedTxs),
	}

	// Execute transactions on a sandbox state to determine the resulting StateRoot
	sandboxState, err := state.New(head.Header.StateRoot, bc.stateDB.Store())
	if err != nil {
		return nil, fmt.Errorf("failed to create sandbox state: %w", err)
	}

	computedRoot, _, err := ExecuteTransactions(orderedTxs, sandboxState, candidateHeader)
	if err != nil {
		return nil, fmt.Errorf("failed to execute transactions for proposal: %w", err)
	}
	candidateHeader.StateRoot = computedRoot

	return &types.Block{
		Header:       candidateHeader,
		Transactions: orderedTxs,
	}, nil
}

// CommitBlock permanently incorporates a block into the ledger following BFT consensus finalization.
func (bc *Blockchain) CommitBlock(block *types.Block, cert *consensus.CommitCertificate) error {
	bc.mu.Lock()
	defer bc.mu.Unlock()

	if block == nil || cert == nil {
		return errors.New("block or commit certificate is nil")
	}

	head := bc.blocks[len(bc.blocks)-1]
	if block.Header.ParentHash != head.Hash() {
		return fmt.Errorf("cannot commit block with invalid parent: expected %s, got %s",
			head.Hash().Hex(), block.Header.ParentHash.Hex())
	}

	if cert.BlockHash != block.Hash() {
		return fmt.Errorf("commit certificate block hash mismatch: cert has %s, block has %s",
			cert.BlockHash.Hex(), block.Hash().Hex())
	}

	// Execute transactions directly on the active world state
	computedRoot, _, err := ExecuteTransactions(block.Transactions, bc.stateDB, block.Header)
	if err != nil {
		return fmt.Errorf("failed to execute block transactions during commit: %w", err)
	}

	if computedRoot != block.Header.StateRoot {
		return fmt.Errorf("state root mismatch on commit: computed %s, block has %s",
			computedRoot.Hex(), block.Header.StateRoot.Hex())
	}

	// Persist finalized state trie to LevelDB
	if _, err := bc.stateDB.Commit(); err != nil {
		return fmt.Errorf("failed to commit state trie to disk: %w", err)
	}

	// Evict confirmed transactions from the mempool
	if bc.txPool != nil {
		bc.txPool.RemoveConfirmed(block.Transactions)
	}

	// Append finalized block to chain
	blkHash := block.Hash()
	bc.blocks = append(bc.blocks, block)
	bc.byHash[blkHash] = block
	bc.certificates[blkHash] = cert

	return nil
}
