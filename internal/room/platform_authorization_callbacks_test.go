package room

import (
	"context"
	"testing"
)

func TestAuthorizationCallbackRoutesKeepProviderAndLifecycle(t *testing.T) {
	var routes authorizationCallbackRoutes
	a, b := SpaceContext{SpaceID: "a"}, SpaceContext{SpaceID: "b"}
	ctx, cancel := context.WithCancel(t.Context())
	if routes.register("alpha", "state", a, ctx) != nil || routes.register("beta", "state", b, t.Context()) != nil {
		t.Fatal("provider namespaces collided")
	}
	if _, ok := routes.lookup("other", "state"); ok {
		t.Fatal("wrong provider borrowed callback")
	}
	if got, ok := routes.lookup("alpha", "state"); !ok || got != a {
		t.Fatal("original callback missing")
	}
	cancel()
	if _, ok := routes.lookup("alpha", "state"); ok {
		t.Fatal("cancelled runtime retained callback")
	}
	if got, ok := routes.lookup("beta", "state"); !ok || got != b {
		t.Fatal("other provider callback was removed")
	}
	routes.remove("beta", "state")
	if _, ok := routes.lookup("beta", "state"); ok {
		t.Fatal("completed callback remained")
	}
}
