package p2p

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"

	libp2p "github.com/libp2p/go-libp2p"
	"github.com/libp2p/go-libp2p/core/crypto"
	"github.com/libp2p/go-libp2p/core/host"
	"github.com/libp2p/go-libp2p/core/peer"
	"github.com/libp2p/go-libp2p/p2p/security/noise"
	yamux "github.com/libp2p/go-libp2p/p2p/muxer/yamux"
	multiaddr "github.com/multiformats/go-multiaddr"
)

// HostConfig defines the configuration parameters for initializing a libp2p host.
type HostConfig struct {
	ListenAddress string // e.g., "/ip4/0.0.0.0/tcp/9001"
	PrivateKey    crypto.PrivKey
	DataDir       string // Persistent identity storage directory
	EnableRelay   bool
}

// GenerateIdentity generates a new Ed25519 keypair for peer identity.
func GenerateIdentity() (crypto.PrivKey, crypto.PubKey, error) {
	return crypto.GenerateEd25519Key(rand.Reader)
}

// DeterministicIdentity generates a reproducible Ed25519 keypair from a seed string.
func DeterministicIdentity(seedStr string) (crypto.PrivKey, crypto.PubKey, error) {
	h := sha256.Sum256([]byte(seedStr))
	return crypto.GenerateEd25519Key(bytes.NewReader(h[:]))
}

// KeyFromHex parses a hex-encoded private key for persistent node identity.
func KeyFromHex(hexKey string) (crypto.PrivKey, error) {
	raw, err := hex.DecodeString(hexKey)
	if err != nil {
		return nil, fmt.Errorf("invalid hex private key: %w", err)
	}
	return crypto.UnmarshalPrivateKey(raw)
}

// KeyToHex encodes a private key into a hex string for storage.
func KeyToHex(privKey crypto.PrivKey) (string, error) {
	raw, err := crypto.MarshalPrivateKey(privKey)
	if err != nil {
		return "", err
	}
	return hex.EncodeToString(raw), nil
}

// LoadOrGenerateIdentity loads a persistent Ed25519 identity from the data directory,
// or generates and saves a new one if none exists.
func LoadOrGenerateIdentity(dataDir string) (crypto.PrivKey, error) {
	if dataDir == "" || dataDir == ":memory:" {
		// Ephemeral identity
		priv, _, err := GenerateIdentity()
		return priv, err
	}

	keyPath := filepath.Join(dataDir, "node_key")
	data, err := os.ReadFile(keyPath)
	if err == nil && len(data) > 0 {
		// Load existing key from disk
		hexStr := string(data)
		priv, parseErr := KeyFromHex(hexStr)
		if parseErr == nil {
			return priv, nil
		}
		// If parse fails, regenerate
	}

	// Generate new persistent identity
	priv, _, err := GenerateIdentity()
	if err != nil {
		return nil, fmt.Errorf("failed to generate node identity: %w", err)
	}

	// Ensure the directory exists
	if err := os.MkdirAll(dataDir, 0700); err != nil {
		return nil, fmt.Errorf("failed to create identity directory: %w", err)
	}

	hexStr, err := KeyToHex(priv)
	if err != nil {
		return priv, nil // Return key even if we can't persist
	}

	if err := os.WriteFile(keyPath, []byte(hexStr), 0600); err != nil {
		return priv, nil // Return key even if we can't persist
	}

	return priv, nil
}

// NewHost creates and initializes a libp2p node with Noise encryption and Yamux stream multiplexing.
func NewHost(ctx context.Context, cfg HostConfig) (host.Host, error) {
	if cfg.PrivateKey == nil {
		if cfg.DataDir != "" && cfg.DataDir != ":memory:" {
			priv, err := LoadOrGenerateIdentity(cfg.DataDir)
			if err != nil {
				return nil, fmt.Errorf("failed to load/generate host identity: %w", err)
			}
			cfg.PrivateKey = priv
		} else {
			priv, _, err := GenerateIdentity()
			if err != nil {
				return nil, fmt.Errorf("failed to generate host identity: %w", err)
			}
			cfg.PrivateKey = priv
		}
	}

	listenAddr, err := multiaddr.NewMultiaddr(cfg.ListenAddress)
	if err != nil {
		return nil, fmt.Errorf("invalid listen multiaddress %s: %w", cfg.ListenAddress, err)
	}

	opts := []libp2p.Option{
		libp2p.Identity(cfg.PrivateKey),
		libp2p.ListenAddrs(listenAddr),
		libp2p.Security(noise.ID, noise.New),
		libp2p.Muxer(yamux.ID, yamux.DefaultTransport),
		libp2p.DefaultTransports,
	}

	if cfg.EnableRelay {
		opts = append(opts, libp2p.EnableRelay())
	}

	h, err := libp2p.New(opts...)
	if err != nil {
		return nil, fmt.Errorf("failed to create libp2p host: %w", err)
	}

	return h, nil
}

// GetMultiaddresses returns all full multiaddresses (including peer ID) for the host.
func GetMultiaddresses(h host.Host) ([]string, error) {
	peerID := h.ID()
	addrs := h.Addrs()
	result := make([]string, 0, len(addrs))

	for _, addr := range addrs {
		fullAddr, err := multiaddr.NewMultiaddr(fmt.Sprintf("%s/p2p/%s", addr.String(), peerID.String()))
		if err != nil {
			continue
		}
		result = append(result, fullAddr.String())
	}
	return result, nil
}

// ParsePeerAddrInfo parses a multiaddress string containing a peer ID into peer.AddrInfo.
func ParsePeerAddrInfo(addrStr string) (*peer.AddrInfo, error) {
	ma, err := multiaddr.NewMultiaddr(addrStr)
	if err != nil {
		return nil, fmt.Errorf("invalid multiaddress: %w", err)
	}
	return peer.AddrInfoFromP2pAddr(ma)
}
