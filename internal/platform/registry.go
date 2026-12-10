package platform

import (
	"fmt"
	"sort"
)

// Registry keeps the set of available platform clients and the default
// platform used for legacy configuration.
type Registry struct {
	clients   map[string]Client
	defaultID string
}

// NewRegistry builds a registry. The default platform must be registered.
func NewRegistry(defaultID string, clients ...Client) (*Registry, error) {
	r := &Registry{
		clients:   make(map[string]Client, len(clients)),
		defaultID: defaultID,
	}
	for _, client := range clients {
		if err := r.Register(client); err != nil {
			return nil, err
		}
	}
	if _, ok := r.clients[defaultID]; !ok {
		return nil, fmt.Errorf("plataforma por defecto desconocida: %s", defaultID)
	}
	return r, nil
}

// Register adds a platform client. A nil or duplicate client is rejected.
func (r *Registry) Register(client Client) error {
	if client == nil {
		return fmt.Errorf("no se puede registrar un cliente de plataforma nulo")
	}
	id := client.ID()
	if id == "" {
		return fmt.Errorf("el cliente de plataforma no tiene ID")
	}
	if _, exists := r.clients[id]; exists {
		return fmt.Errorf("plataforma duplicada: %s", id)
	}
	r.clients[id] = client
	return nil
}

// Get returns the client for a platform ID.
func (r *Registry) Get(id string) (Client, bool) {
	client, ok := r.clients[id]
	return client, ok
}

// ClientFor returns an error when the platform is not registered.
func (r *Registry) ClientFor(id string) (Client, error) {
	client, ok := r.Get(id)
	if !ok {
		return nil, fmt.Errorf("plataforma no soportada: %s", id)
	}
	return client, nil
}

// DefaultID returns the platform used for legacy users without a platform.
func (r *Registry) DefaultID() string {
	return r.defaultID
}

// Default returns the default platform client.
func (r *Registry) Default() (Client, bool) {
	return r.Get(r.defaultID)
}

// List returns every registered platform, sorted by ID.
func (r *Registry) List() []Info {
	infos := make([]Info, 0, len(r.clients))
	for _, client := range r.clients {
		infos = append(infos, Info{ID: client.ID(), Name: client.Name()})
	}
	sort.Slice(infos, func(i, j int) bool {
		return infos[i].ID < infos[j].ID
	})
	return infos
}

// Info describes a registered platform without exposing its client.
type Info struct {
	ID   string
	Name string
}
