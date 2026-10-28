package mempool

import (
	"errors"
	"fmt"
	"math/big"
	"sort"
	"sync"

	"chainRWA/core/state"
	"chainRWA/core/types"
)

var (
	ErrPoolFull         = errors.New("txpool is full: gas price too low for eviction")
	ErrAlreadyKnown     = errors.New("transaction already exists in txpool")
	ErrNonceTooLow      = errors.New("transaction nonce too low")
	ErrInsufficientFund = errors.New("insufficient balance to pay for gas and value")
	ErrInvalidSignature = errors.New("invalid transaction signature")
)

// TxPoolConfig configures memory limits and admission parameters for the transaction pool.
type TxPoolConfig struct {
	MaxPoolSize int      // Maximum number of transactions allowed in the pool
	MinGasPrice *big.Int // Minimum required gas price
}

// DefaultTxPoolConfig provides safe production defaults.
var DefaultTxPoolConfig = TxPoolConfig{
	MaxPoolSize: 5000,
	MinGasPrice: big.NewInt(1_000_000_000), // 1 Gwei
}

// TxPool is a thread-safe staging area for verified transactions awaiting block inclusion.
type TxPool struct {
	mu     sync.RWMutex
	config TxPoolConfig

	stateDB *state.StateDB

	// Lookup maps
	all        map[types.Hash]*types.Transaction
	senderTxs  map[types.Address]map[uint64]*types.Transaction
}

// NewTxPool creates a new transaction mempool instance.
func NewTxPool(cfg TxPoolConfig, stateDB *state.StateDB) *TxPool {
	if cfg.MaxPoolSize <= 0 {
		cfg.MaxPoolSize = DefaultTxPoolConfig.MaxPoolSize
	}
	if cfg.MinGasPrice == nil {
		cfg.MinGasPrice = DefaultTxPoolConfig.MinGasPrice
	}

	return &TxPool{
		config:    cfg,
		stateDB:   stateDB,
		all:       make(map[types.Hash]*types.Transaction),
		senderTxs: make(map[types.Address]map[uint64]*types.Transaction),
	}
}

// SetStateDB updates the reference state used for balance and nonce validation.
func (p *TxPool) SetStateDB(db *state.StateDB) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.stateDB = db
}

// Add validates and inserts a transaction into the mempool.
func (p *TxPool) Add(tx *types.Transaction) error {
	if tx == nil {
		return errors.New("cannot add nil transaction to pool")
	}

	// 1. Format check
	if err := tx.Validate(); err != nil {
		return fmt.Errorf("transaction format invalid: %w", err)
	}

	if tx.GasPrice != nil && tx.GasPrice.Cmp(p.config.MinGasPrice) < 0 {
		return fmt.Errorf("gas price %s below minimum pool threshold %s", tx.GasPrice.String(), p.config.MinGasPrice.String())
	}

	// 2. Cryptographic signature check: recover sender
	sender, err := tx.Sender()
	if err != nil {
		return fmt.Errorf("%w: %v", ErrInvalidSignature, err)
	}

	p.mu.Lock()
	defer p.mu.Unlock()

	txHash := tx.Hash()

	// 3. Duplicate check
	if _, exists := p.all[txHash]; exists {
		return ErrAlreadyKnown
	}

	// 4. Nonce sequencing check against state database
	if p.stateDB != nil {
		stateNonce := p.stateDB.GetNonce(sender)
		if tx.Nonce < stateNonce {
			return fmt.Errorf("%w: tx nonce %d, state nonce %d", ErrNonceTooLow, tx.Nonce, stateNonce)
		}

		// 5. State balance check
		totalCost := tx.Cost()
		senderBalance := p.stateDB.GetBalance(sender)
		if senderBalance.Cmp(totalCost) < 0 {
			return fmt.Errorf("%w: required %s, available %s", ErrInsufficientFund, totalCost.String(), senderBalance.String())
		}
	}

	// Check if this sender already has a transaction with the identical nonce
	if senderMap, ok := p.senderTxs[sender]; ok {
		if existing, ok := senderMap[tx.Nonce]; ok {
			// Replacement policy: new tx must have higher gas price to replace existing
			if tx.GasPrice.Cmp(existing.GasPrice) <= 0 {
				return fmt.Errorf("replacement transaction underpriced: existing %s, new %s", existing.GasPrice, tx.GasPrice)
			}
			// Remove replaced transaction
			delete(p.all, existing.Hash())
		}
	} else {
		p.senderTxs[sender] = make(map[uint64]*types.Transaction)
	}

	// 6. Enforce Bounded Pool Capacity & Eviction Policy
	if len(p.all) >= p.config.MaxPoolSize {
		// Find lowest gas price transaction in the pool
		var lowestTx *types.Transaction
		for _, candidate := range p.all {
			if lowestTx == nil || candidate.GasPrice.Cmp(lowestTx.GasPrice) < 0 {
				lowestTx = candidate
			}
		}

		if lowestTx != nil && tx.GasPrice.Cmp(lowestTx.GasPrice) <= 0 {
			return ErrPoolFull
		}

		// Evict the lowest transaction
		p.removeInternal(lowestTx)
	}

	// Insert transaction into pool
	p.all[txHash] = tx
	p.senderTxs[sender][tx.Nonce] = tx

	return nil
}

// removeInternal removes a transaction without locking.
func (p *TxPool) removeInternal(tx *types.Transaction) {
	delete(p.all, tx.Hash())
	sender, err := tx.Sender()
	if err == nil {
		if senderMap, ok := p.senderTxs[sender]; ok {
			delete(senderMap, tx.Nonce)
			if len(senderMap) == 0 {
				delete(p.senderTxs, sender)
			}
		}
	}
}

// RemoveConfirmed removes confirmed transactions once included in a finalized block.
func (p *TxPool) RemoveConfirmed(txs []*types.Transaction) {
	p.mu.Lock()
	defer p.mu.Unlock()

	for _, tx := range txs {
		if tx != nil {
			p.removeInternal(tx)
		}
	}
}

// GetPendingTransactions returns up to limit transactions sorted by GasPrice descending (highest fee first),
// with secondary tie-breaking by Nonce ascending.
func (p *TxPool) GetPendingTransactions(limit int) []*types.Transaction {
	p.mu.RLock()
	defer p.mu.RUnlock()

	if len(p.all) == 0 || limit <= 0 {
		return []*types.Transaction{}
	}

	txs := make([]*types.Transaction, 0, len(p.all))
	for _, tx := range p.all {
		txs = append(txs, tx)
	}

	// Sort transactions: highest GasPrice first; if equal, lower Nonce first
	sort.Slice(txs, func(i, j int) bool {
		cmp := txs[i].GasPrice.Cmp(txs[j].GasPrice)
		if cmp != 0 {
			return cmp > 0
		}
		return txs[i].Nonce < txs[j].Nonce
	})

	if limit > len(txs) {
		limit = len(txs)
	}
	res := make([]*types.Transaction, limit)
	copy(res, txs[:limit])
	return res
}

// Get retrieves a transaction by its hash.
func (p *TxPool) Get(hash types.Hash) *types.Transaction {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.all[hash]
}

// Has checks if a transaction is in the pool.
func (p *TxPool) Has(hash types.Hash) bool {
	p.mu.RLock()
	defer p.mu.RUnlock()
	_, exists := p.all[hash]
	return exists
}

// Count returns the number of transactions currently in the pool.
func (p *TxPool) Count() int {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return len(p.all)
}

// Clear flushes all transactions from the pool.
func (p *TxPool) Clear() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.all = make(map[types.Hash]*types.Transaction)
	p.senderTxs = make(map[types.Address]map[uint64]*types.Transaction)
}
