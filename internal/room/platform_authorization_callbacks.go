package room

import (
	"context"
	"sync"
)

// Callback routes are transient transport bindings for both private and shared
// applications. They locate an original runtime; that runtime still verifies
// the browser, owner, application and authorization before exchanging a code.
type authorizationCallbackRoutes struct {
	mu     sync.Mutex
	routes map[string]authorizationCallbackRoute
}

type authorizationCallbackRoute struct {
	space SpaceContext
	ctx   context.Context
}

func (routes *authorizationCallbackRoutes) register(provider, state string, space SpaceContext, ctx context.Context) error {
	if provider == "" || state == "" {
		return ErrIdentity
	}
	state = provider + ":" + state
	routes.mu.Lock()
	defer routes.mu.Unlock()
	if state == "" || ctx.Err() != nil {
		return ErrIdentity
	}
	if _, exists := routes.routes[state]; exists {
		return ErrConflict
	}
	if routes.routes == nil {
		routes.routes = map[string]authorizationCallbackRoute{}
	}
	routes.routes[state] = authorizationCallbackRoute{space: space, ctx: ctx}
	return nil
}

func (routes *authorizationCallbackRoutes) lookup(provider, state string) (SpaceContext, bool) {
	state = provider + ":" + state
	routes.mu.Lock()
	defer routes.mu.Unlock()
	route, ok := routes.routes[state]
	if !ok || route.ctx.Err() != nil {
		delete(routes.routes, state)
		return SpaceContext{}, false
	}
	return route.space, true
}

func (routes *authorizationCallbackRoutes) remove(provider, state string) {
	state = provider + ":" + state
	routes.mu.Lock()
	defer routes.mu.Unlock()
	delete(routes.routes, state)
}

func (m *roomManager) authorizationCallbackRoutes() *authorizationCallbackRoutes {
	if a := m.config.access; a != nil && a.spaces != nil {
		return &a.spaces.authorizationCallbacks
	}
	return nil
}
