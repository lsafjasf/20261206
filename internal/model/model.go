// Package model contains the transport-independent domain model used by the
// deprecation call-site service.
package model

import "fmt"

// Definition is the source location of a symbol. It is part of an old call
// snapshot and is deliberately kept separate from the definition resolved in
// the repository catalog.
type Definition struct {
	File   string `json:"file"`
	Line   int    `json:"line"`
	Column int    `json:"column,omitempty"`
}

func (d Definition) Valid() bool {
	return d.File != "" && d.Line > 0
}

func (d Definition) Key() string {
	return fmt.Sprintf("%s:%d:%d", d.File, d.Line, d.Column)
}

// Parameter describes a public symbol signature. MapsTo is an explicit,
// reviewed mapping from an old parameter to a replacement parameter. No
// parameter is ever renamed from an unknown argument by inference.
type Parameter struct {
	Name     string `json:"name"`
	Type     string `json:"type,omitempty"`
	Required bool   `json:"required,omitempty"`
	MapsTo   string `json:"mapsTo,omitempty"`
}

type Signature struct {
	Parameters []Parameter `json:"parameters,omitempty"`
}

type Deprecation struct {
	Since          string `json:"since,omitempty"`
	ReleaseBatch   string `json:"releaseBatch,omitempty"`
	Message        string `json:"message,omitempty"`
	RemovalVersion string `json:"removalVersion,omitempty"`
}

// Symbol is identified by a stable SymbolID across repository versions. The
// qualified name and definition may move without changing that identity.
type Symbol struct {
	ID                  string       `json:"id"`
	QualifiedName       string       `json:"qualifiedName"`
	Kind                string       `json:"kind,omitempty"`
	Definition          Definition   `json:"definition"`
	Status              string       `json:"status"`
	Deprecation         *Deprecation `json:"deprecation,omitempty"`
	ReplacementSymbolID string       `json:"replacementSymbolId,omitempty"`
	Signature           Signature    `json:"signature,omitempty"`
}

func (s Symbol) Deprecated() bool {
	return s.Status == "deprecated"
}

type RepositoryVersion struct {
	ID           string   `json:"id"`
	Version      string   `json:"version"`
	ReleaseBatch string   `json:"releaseBatch"`
	Commit       string   `json:"commit,omitempty"`
	Symbols      []Symbol `json:"symbols"`
}

type Repository struct {
	ID       string              `json:"id"`
	Language string              `json:"language"`
	Package  string              `json:"package"`
	Versions []RepositoryVersion `json:"versions"`
}

type CatalogFile struct {
	Repositories []Repository `json:"repositories"`
}

type CallArgument struct {
	Name     string `json:"name,omitempty"`
	Position int    `json:"position,omitempty"`
	Value    any    `json:"value"`
}

// Call is a call-site from a captured caller snapshot.
type Call struct {
	ID                  string         `json:"id"`
	Language            string         `json:"language"`
	Package             string         `json:"package"`
	PackageVersion      string         `json:"packageVersion"`
	SymbolID            string         `json:"symbolId"`
	SymbolQualifiedName string         `json:"symbolQualifiedName"`
	File                string         `json:"file"`
	Line                int            `json:"line"`
	Column              int            `json:"column,omitempty"`
	Definition          Definition     `json:"definition"`
	Arguments           []CallArgument `json:"arguments,omitempty"`
}

type CallSnapshot struct {
	SchemaVersion int    `json:"schemaVersion"`
	SnapshotID    string `json:"snapshotId"`
	CallerID      string `json:"callerId"`
	CallerVersion string `json:"callerVersion"`
	ReleaseBatch  string `json:"releaseBatch"`
	CapturedAt    string `json:"capturedAt"`
	Calls         []Call `json:"calls"`
}

type CallerVersion struct {
	Version      string `json:"version"`
	ReleaseBatch string `json:"releaseBatch"`
	SnapshotID   string `json:"snapshotId"`
	SnapshotFile string `json:"snapshotFile"`
	SHA256       string `json:"sha256"`
}

type Caller struct {
	ID             string          `json:"id"`
	Name           string          `json:"name,omitempty"`
	CurrentVersion string          `json:"currentVersion"`
	Versions       []CallerVersion `json:"versions"`
}

type CallersFile struct {
	Callers []Caller `json:"callers"`
}
