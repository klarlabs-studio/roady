package application

import "github.com/felixgeelhaar/roady/pkg/domain"

// domainRepo embeds the full interface so stubs only implement the
// methods a test exercises.
type domainRepo = domain.Repository
