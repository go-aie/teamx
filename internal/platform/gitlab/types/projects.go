// Package types owns the pure GitLab project values shared by queries and saved receipts.
package types

type Project struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
	Path string `json:"path_with_namespace"`
}

type ProjectPage struct {
	Projects []Project `json:"projects"`
	NextPage int       `json:"next_page"`
}
