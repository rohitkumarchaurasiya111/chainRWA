package p2p

import (
	"context"
	"fmt"
	"sync"
	"time"

	dht "github.com/libp2p/go-libp2p-kad-dht"
	"github.com/libp2p/go-libp2p/core/host"
	"github.com/libp2p/go-libp2p/core/peer"
	"github.com/libp2p/go-libp2p/p2p/discovery/mdns"
	drouting "github.com/libp2p/go-libp2p/p2p/discovery/routing"
	dutil "github.com/libp2p/go-libp2p/p2p/discovery/util"
)

// MDNSServiceName is the multicast DNS service identifier for ChainRWA local testnet discovery.
const MDNSServiceName = "_chainrwa_p2p._udp"

// DHTRendezvous is the rendezvous namespace for DHT-based peer discovery.
const DHTRendezvous = "chainrwa/validators/1.0.0"

// DiscoveryManager orchestrates bootstrap connectivity, local mDNS, and Kademlia DHT peer discovery.
type DiscoveryManager struct {
	host       host.Host
	ctx        context.Context
	cancel     context.CancelFunc
	mdns       mdns.Service
	kadDHT     *dht.IpfsDHT
	peersLock  sync.RWMutex
	knownPeers map[peer.ID]peer.AddrInfo
	onConnect  func(peer.AddrInfo)
}

// mdnsNotifee implements mdns.Notifee to handle peers discovered on the local area network.
type mdnsNotifee struct {
	dm *DiscoveryManager
}

func (n *mdnsNotifee) HandlePeerFound(pi peer.AddrInfo) {
	if pi.ID == n.dm.host.ID() {
		return // Ignore self
	}

	n.dm.peersLock.Lock()
	if _, exists := n.dm.knownPeers[pi.ID]; exists {
		n.dm.peersLock.Unlock()
		return
	}
	n.dm.knownPeers[pi.ID] = pi
	n.dm.peersLock.Unlock()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	if err := n.dm.host.Connect(ctx, pi); err == nil {
		if n.dm.onConnect != nil {
			n.dm.onConnect(pi)
		}
	}
}

// NewDiscoveryManager creates and initializes the peer discovery subsystem.
func NewDiscoveryManager(ctx context.Context, h host.Host, onConnect func(peer.AddrInfo)) *DiscoveryManager {
	ctx, cancel := context.WithCancel(ctx)
	return &DiscoveryManager{
		host:       h,
		ctx:        ctx,
		cancel:     cancel,
		knownPeers: make(map[peer.ID]peer.AddrInfo),
		onConnect:  onConnect,
	}
}

// ConnectBootstrapPeers parses multiaddress strings and connects to the seed bootstrap nodes.
func (dm *DiscoveryManager) ConnectBootstrapPeers(ctx context.Context, bootstrapAddrs []string) ([]peer.ID, error) {
	var connected []peer.ID

	for _, addrStr := range bootstrapAddrs {
		if addrStr == "" {
			continue
		}
		info, err := ParsePeerAddrInfo(addrStr)
		if err != nil {
			return connected, fmt.Errorf("invalid bootstrap address %q: %w", addrStr, err)
		}

		if info.ID == dm.host.ID() {
			continue // Do not attempt to connect to self
		}

		// Connect to the bootstrap peer with a per-peer timeout
		connCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
		if err := dm.host.Connect(connCtx, *info); err != nil {
			cancel()
			// Non-fatal if bootstrap node is currently offline or warming up
			continue
		}
		cancel()

		dm.peersLock.Lock()
		dm.knownPeers[info.ID] = *info
		dm.peersLock.Unlock()

		connected = append(connected, info.ID)

		if dm.onConnect != nil {
			dm.onConnect(*info)
		}
	}

	return connected, nil
}

// StartMDNS enables local multicast DNS peer discovery for zero-config clustering.
func (dm *DiscoveryManager) StartMDNS() error {
	service := mdns.NewMdnsService(dm.host, MDNSServiceName, &mdnsNotifee{dm: dm})
	if err := service.Start(); err != nil {
		return fmt.Errorf("failed to start mDNS service: %w", err)
	}
	dm.mdns = service
	return nil
}

// StartDHT initializes Kademlia DHT discovery in server mode and begins advertising on
// the ChainRWA validator rendezvous namespace. Discovered peers are automatically connected.
func (dm *DiscoveryManager) StartDHT(bootstrapPeers []peer.AddrInfo) error {
	kadDHT, err := dht.New(dm.host, dht.Mode(dht.ModeServer))
	if err != nil {
		return fmt.Errorf("failed to create Kademlia DHT: %w", err)
	}
	dm.kadDHT = kadDHT

	if err := kadDHT.Bootstrap(dm.ctx); err != nil {
		return fmt.Errorf("failed to bootstrap DHT: %w", err)
	}

	// Connect to bootstrap peers for DHT seeding
	for _, pi := range bootstrapPeers {
		if pi.ID == dm.host.ID() {
			continue
		}
		connCtx, cancel := context.WithTimeout(dm.ctx, 10*time.Second)
		_ = dm.host.Connect(connCtx, pi)
		cancel()
	}

	// Advertise on the rendezvous namespace
	routingDiscovery := drouting.NewRoutingDiscovery(kadDHT)
	dutil.Advertise(dm.ctx, routingDiscovery, DHTRendezvous)

	// Background goroutine to discover and connect to new peers
	go dm.dhtDiscoveryLoop(routingDiscovery)

	return nil
}

// dhtDiscoveryLoop continuously searches for new peers via the DHT rendezvous namespace.
func (dm *DiscoveryManager) dhtDiscoveryLoop(routingDiscovery *drouting.RoutingDiscovery) {
	for {
		select {
		case <-dm.ctx.Done():
			return
		default:
		}

		peerChan, err := routingDiscovery.FindPeers(dm.ctx, DHTRendezvous)
		if err != nil {
			time.Sleep(5 * time.Second)
			continue
		}

		for pi := range peerChan {
			if pi.ID == dm.host.ID() || pi.ID == "" {
				continue
			}

			dm.peersLock.Lock()
			_, known := dm.knownPeers[pi.ID]
			if !known {
				dm.knownPeers[pi.ID] = pi
			}
			dm.peersLock.Unlock()

			if !known {
				connCtx, cancel := context.WithTimeout(dm.ctx, 5*time.Second)
				if err := dm.host.Connect(connCtx, pi); err == nil {
					if dm.onConnect != nil {
						dm.onConnect(pi)
					}
				}
				cancel()
			}
		}

		// Re-search every 30 seconds
		select {
		case <-dm.ctx.Done():
			return
		case <-time.After(30 * time.Second):
		}
	}
}

// Close stops discovery services and frees networking resources.
func (dm *DiscoveryManager) Close() error {
	dm.cancel()

	if dm.mdns != nil {
		_ = dm.mdns.Close()
	}
	if dm.kadDHT != nil {
		_ = dm.kadDHT.Close()
	}
	return nil
}

// ConnectedPeers returns a slice of currently connected peer IDs.
func (dm *DiscoveryManager) ConnectedPeers() []peer.ID {
	return dm.host.Network().Peers()
}

// KnownPeerCount returns the number of discovered peers.
func (dm *DiscoveryManager) KnownPeerCount() int {
	dm.peersLock.RLock()
	defer dm.peersLock.RUnlock()
	return len(dm.knownPeers)
}
