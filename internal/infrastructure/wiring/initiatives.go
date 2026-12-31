package wiring

import (
	"github.com/felixgeelhaar/roady/pkg/application"
	"github.com/felixgeelhaar/roady/pkg/storage"
)

// NewInitiativeService works on the user's initiatives from the repository in
// here.
func NewInitiativeService(here, actor string) (*application.InitiativeService, error) {
	store, err := storage.NewInitiativeStore()
	if err != nil {
		return nil, err
	}
	read := func(dir string) (application.Checkout, error) {
		checkout, err := storage.ReadCheckout(dir)
		if err != nil {
			return nil, err
		}
		return checkout, nil
	}
	return application.NewInitiativeService(store, read, here, actor), nil
}
