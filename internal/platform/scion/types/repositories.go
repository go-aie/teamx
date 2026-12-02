// Package types owns pure Scion repository values shared by queries and receipts.
package types

import "strings"

type RepositoryEvidence struct {
	Name    string `json:"name"`
	Created int64  `json:"created_at_ms"`
}

func (r RepositoryEvidence) Valid() bool { return ValidRepository(r.Name) && r.Created > 0 }

func ValidRepository(s string) bool {
	parts := strings.Split(s, "/")
	if len(parts) < 2 {
		return false
	}
	for _, p := range parts {
		if !ValidRepositoryPart(p) {
			return false
		}
	}
	return true
}

func ValidRepositoryPart(p string) bool {
	return p != "" && p != "." && p != ".." && len(p) <= 128 && strings.Trim(p, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789-_.") == ""
}

type Repository struct {
	RepositoryEvidence
	Description string `json:"description"`
}

type RepositoryPage struct {
	Repositories  []Repository `json:"repositories"`
	Truncated     bool         `json:"truncated"`
	NextPageToken string       `json:"next_page_token,omitempty"`
}
