// Package fix owns selected-target remediation and its private recovery journal.
// Its only automatic operation is the pure ENV003 missing-PATH proposal.
package fix

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"time"
)

const (
	MaxPath    = 64 << 10
	MaxEntries = 1024
	MaxProfile = 1 << 20
	MaxJournal = 16 << 20
	MaxRecords = 128
)

var (
	ErrTarget   = errors.New("fix target could not be safely inspected or written")
	ErrScope    = errors.New("target is outside the supported current-user scope")
	ErrManual   = errors.New("target requires manual editing; no supported literal PATH assignment")
	ErrBounds   = errors.New("remediation input or history exceeds its limit")
	ErrConflict = errors.New("target changed; refusing to overwrite unrelated changes")
	ErrJournal  = errors.New("fix history is invalid or corrupted")
	ErrBusy     = errors.New("another remediation is active; retry later")
	ErrPending  = errors.New("an unfinished fix requires explicit resume or undo")
	ErrNotFound = errors.New("fix record does not exist")
)

type TargetSpec struct {
	Kind string `json:"kind"`
	Path string `json:"path"`
}

type Image struct {
	Present   bool   `json:"present"`
	Data      []byte `json:"data"`
	Mode      uint32 `json:"mode"`
	Group     int    `json:"group"`
	ACL       string `json:"acl,omitempty"`
	ValueType uint32 `json:"valueType,omitempty"`
}

func (i Image) Equal(j Image) bool {
	return i.Present == j.Present && bytes.Equal(i.Data, j.Data) && i.Mode == j.Mode && i.Group == j.Group && i.ACL == j.ACL && i.ValueType == j.ValueType
}

func sameMetadata(i, j Image) bool {
	i.Data = nil
	j.Data = nil
	return i.Equal(j)
}

type Target interface {
	Spec() TargetSpec
	Read(context.Context) (Image, error)
	Value(Image) (string, error)
	WithValue(Image, string) (Image, error)
	Swap(context.Context, Image, Image) error
}

type Plan struct {
	RuleID      string
	Target      TargetSpec
	Before      Image
	After       Image
	Removed     []string
	BeforeValue string
	AfterValue  string
	Manual      bool
	Commands    []string
	Reason      string
}

func (p Plan) Changed() bool { return !p.Manual && len(p.Removed) > 0 && !p.Before.Equal(p.After) }

type Record struct {
	Version   int        `json:"version"`
	ID        string     `json:"id"`
	CreatedAt time.Time  `json:"createdAt"`
	RuleID    string     `json:"ruleId"`
	Target    TargetSpec `json:"target"`
	Before    Image      `json:"before"`
	After     Image      `json:"after"`
	State     string     `json:"state"`
	Digest    string     `json:"digest"`
}

func recordDigest(r Record) string {
	r.Digest = ""
	data, _ := json.Marshal(r)
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func validID(id string) bool {
	if len(id) != 32 {
		return false
	}
	for _, c := range id {
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}
	return true
}

// ValidRecordID lets flag validation reject malformed recovery IDs before I/O.
func ValidRecordID(id string) bool { return validID(id) }
