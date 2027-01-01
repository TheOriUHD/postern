package imap

import (
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"hash/fnv"
	"sort"
	"strconv"
	"strings"
	"time"

	goimap "github.com/emersion/go-imap/v2"
)

type goimapUIDSet = goimap.UIDSet

// stateVersion is bumped when the state layout changes incompatibly; an
// unknown version triggers a clean resync (ResetFolder per folder).
const stateVersion = 1

// syncState is the opaque cursor persisted by the engine.
type syncState struct {
	V int `json:"v"`
	// FolderHash fingerprints the reported folder list so Folders is only
	// re-sent when it changed.
	FolderHash string `json:"fh,omitempty"`
	// FoldersAt is when the folder list was last reported.
	FoldersAt time.Time               `json:"fa,omitempty"`
	Folders   map[string]*folderState `json:"f"`
}

// folderState is the per-folder cursor.
//
// Every message with Low <= UID < UIDNext that still exists is in Known;
// messages below Low have not been backfilled yet.
type folderState struct {
	UIDValidity   uint32 `json:"uv"`
	UIDNext       uint32 `json:"un"`             // next UID we have not seen
	HighestModSeq uint64 `json:"ms,omitempty"`   // CONDSTORE
	Low           uint32 `json:"lo"`             // lowest backfilled UID (== UIDNext before the first batch)
	Count         uint32 `json:"n"`              // EXISTS at the end of the last step
	Done          bool   `json:"done,omitempty"` // backfill finished (for BackfillUntil)
	// BackfillUntil is the BackfillBefore cut-off Done refers to (zero =
	// whole history).
	BackfillUntil time.Time `json:"bu,omitempty"`
	Known         uidSet    `json:"k"`
	// Digest holds per-bucket flag digests for CONDSTORE-less change
	// detection (see digests).
	Digest  digests   `json:"d,omitempty"`
	FlagsAt time.Time `json:"fl,omitempty"` // last recent-window flag resync
	FullAt  time.Time `json:"ff,omitempty"` // last full flag resync
	Total   uint32    `json:"t,omitempty"`  // messages to backfill (progress)
	// RelistSince: SyncOptions.StartedAt of the step that began listing the
	// folder from scratch; reported as a provider.Relist when a whole-history
	// backfill ends (a date-bounded one is not: INTERNALDATE windows differ
	// from the stored received time).
	RelistSince time.Time `json:"rs,omitempty"`
	// ExpungeAt: last full UID comparison under CONDSTORE (SY-03).
	ExpungeAt time.Time `json:"xa,omitempty"`
	// Hidden: messages marked \Deleted and not expunged (deleted.go);
	// HiddenNew: the unread ones among them; HiddenChecked: what was synced
	// before this was looked at has been checked.
	Hidden        uidSet `json:"h,omitempty"`
	HiddenNew     uidSet `json:"hn,omitempty"`
	HiddenChecked bool   `json:"hc,omitempty"`
}

func parseState(b []byte) (*syncState, error) {
	st := &syncState{V: stateVersion, Folders: map[string]*folderState{}}
	if len(b) == 0 || string(b) == "null" {
		return st, nil
	}
	if err := json.Unmarshal(b, st); err != nil {
		return nil, err
	}
	if st.V != stateVersion {
		return nil, errors.New("imap: unsupported state version")
	}
	if st.Folders == nil {
		st.Folders = map[string]*folderState{}
	}
	for _, f := range st.Folders {
		if f.Digest == nil {
			f.Digest = digests{}
		}
	}
	return st, nil
}

func (st *syncState) marshal() []byte {
	b, _ := json.Marshal(st)
	return b
}

// uidSet is a sorted set of UIDs stored as ranges. JSON form is an IMAP
// sequence set ("1:5,7,9:12"), which stays compact for dense folders.
type uidSet []uidRange

type uidRange struct{ lo, hi uint32 } // inclusive

func (s uidSet) Len() int {
	n := 0
	for _, r := range s {
		n += int(r.hi - r.lo + 1)
	}
	return n
}

func (s uidSet) Contains(u uint32) bool {
	i := sort.Search(len(s), func(i int) bool { return s[i].hi >= u })
	return i < len(s) && s[i].lo <= u
}

// Add inserts u.
func (s *uidSet) Add(u uint32) {
	l := *s
	i := sort.Search(len(l), func(i int) bool { return l[i].hi+1 >= u })
	if i < len(l) && l[i].lo <= u+1 && u <= l[i].hi+1 {
		if u >= l[i].lo && u <= l[i].hi {
			return
		}
		if u == l[i].hi+1 {
			l[i].hi = u
			if i+1 < len(l) && l[i+1].lo == u+1 {
				l[i].hi = l[i+1].hi
				l = append(l[:i+1], l[i+2:]...)
			}
		} else { // u == lo-1
			l[i].lo = u
		}
		*s = l
		return
	}
	l = append(l, uidRange{})
	copy(l[i+1:], l[i:])
	l[i] = uidRange{u, u}
	*s = l
}

// Remove deletes u.
func (s *uidSet) Remove(u uint32) {
	l := *s
	i := sort.Search(len(l), func(i int) bool { return l[i].hi >= u })
	if i >= len(l) || l[i].lo > u {
		return
	}
	r := l[i]
	switch {
	case r.lo == r.hi:
		l = append(l[:i], l[i+1:]...)
	case u == r.lo:
		l[i].lo++
	case u == r.hi:
		l[i].hi--
	default:
		l = append(l, uidRange{})
		copy(l[i+2:], l[i+1:])
		l[i] = uidRange{r.lo, u - 1}
		l[i+1] = uidRange{u + 1, r.hi}
	}
	*s = l
}

// Max returns the highest UID (0 if empty).
func (s uidSet) Max() uint32 {
	if len(s) == 0 {
		return 0
	}
	return s[len(s)-1].hi
}

// Min returns the lowest UID (0 if empty).
func (s uidSet) Min() uint32 {
	if len(s) == 0 {
		return 0
	}
	return s[0].lo
}

// NthFromTop returns the n-th highest UID (1-based); the lowest UID if the
// set is smaller.
func (s uidSet) NthFromTop(n int) uint32 {
	for i := len(s) - 1; i >= 0; i-- {
		size := int(s[i].hi - s[i].lo + 1)
		if n <= size {
			return s[i].hi - uint32(n-1)
		}
		n -= size
	}
	return s.Min()
}

// Each calls f for every UID in ascending order.
func (s uidSet) Each(f func(u uint32)) {
	for _, r := range s {
		for u := r.lo; ; u++ {
			f(u)
			if u == r.hi {
				break
			}
		}
	}
}

func (s uidSet) String() string {
	var b strings.Builder
	for i, r := range s {
		if i > 0 {
			b.WriteByte(',')
		}
		b.WriteString(strconv.FormatUint(uint64(r.lo), 10))
		if r.hi != r.lo {
			b.WriteByte(':')
			b.WriteString(strconv.FormatUint(uint64(r.hi), 10))
		}
	}
	return b.String()
}

func parseUIDSet(str string) (uidSet, error) {
	var s uidSet
	if str == "" {
		return s, nil
	}
	for _, part := range strings.Split(str, ",") {
		lo, hi, isRange := strings.Cut(part, ":")
		a, err := strconv.ParseUint(lo, 10, 32)
		if err != nil {
			return nil, err
		}
		b := a
		if isRange {
			if b, err = strconv.ParseUint(hi, 10, 32); err != nil {
				return nil, err
			}
		}
		if b < a {
			a, b = b, a
		}
		if n := len(s); n > 0 && uint32(a) <= s[n-1].hi+1 {
			if uint32(b) > s[n-1].hi {
				s[n-1].hi = uint32(b)
			}
			continue
		}
		s = append(s, uidRange{uint32(a), uint32(b)})
	}
	return s, nil
}

func (s uidSet) MarshalJSON() ([]byte, error) { return json.Marshal(s.String()) }

func (s *uidSet) UnmarshalJSON(b []byte) error {
	var str string
	if err := json.Unmarshal(b, &str); err != nil {
		return err
	}
	v, err := parseUIDSet(str)
	if err != nil {
		return err
	}
	*s = v
	return nil
}

// --- flag digests ---

// bucketShift groups UIDs into buckets of 64 for flag digests.
const bucketShift = 6

// digests maps bucket index (uid>>bucketShift) to the XOR of per-message
// flag hashes, letting the adapter detect flag changes without CONDSTORE
// and without storing every message's flags. A bucket with digest 0 whose
// members are unknown is marked dirty (dirtyDigest) and reported in full on
// the next resync.
type digests map[uint32]uint32

const dirtyDigest = 0xFFFFFFFF

func flagHash(uid uint32, flags string) uint32 {
	h := fnv.New32a()
	var b [4]byte
	binary.LittleEndian.PutUint32(b[:], uid)
	_, _ = h.Write(b[:])
	_, _ = h.Write([]byte(flags))
	v := h.Sum32()
	if v == 0 || v == dirtyDigest {
		v = 1
	}
	return v
}

func (d digests) add(uid uint32, flags string) {
	k := uid >> bucketShift
	if d[k] == dirtyDigest {
		return
	}
	d[k] ^= flagHash(uid, flags)
}

func (d digests) markDirty(uid uint32) { d[uid>>bucketShift] = dirtyDigest }

// MarshalJSON encodes as base64 of (uvarint delta bucket, uint32 digest)*.
func (d digests) MarshalJSON() ([]byte, error) {
	keys := make([]uint32, 0, len(d))
	for k := range d {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool { return keys[i] < keys[j] })
	buf := make([]byte, 0, len(keys)*6)
	var prev uint32
	var tmp [binary.MaxVarintLen32]byte
	for _, k := range keys {
		n := binary.PutUvarint(tmp[:], uint64(k-prev))
		buf = append(buf, tmp[:n]...)
		buf = binary.LittleEndian.AppendUint32(buf, d[k])
		prev = k
	}
	return json.Marshal(base64.RawStdEncoding.EncodeToString(buf))
}

func (d *digests) UnmarshalJSON(b []byte) error {
	var str string
	if err := json.Unmarshal(b, &str); err != nil {
		return err
	}
	raw, err := base64.RawStdEncoding.DecodeString(str)
	if err != nil {
		return err
	}
	out := digests{}
	var prev uint32
	for len(raw) > 0 {
		delta, n := binary.Uvarint(raw)
		if n <= 0 || len(raw) < n+4 {
			return errors.New("imap: corrupt flag digests")
		}
		prev += uint32(delta)
		out[prev] = binary.LittleEndian.Uint32(raw[n : n+4])
		raw = raw[n+4:]
	}
	*d = out
	return nil
}

// fromIMAPSet converts a go-imap UID set (static ranges) to a uidSet.
func fromIMAPSet(ns interface{}) uidSet {
	us, ok := ns.(goimapUIDSet)
	if !ok {
		return nil
	}
	rs := make([]uidRange, 0, len(us))
	for _, r := range us {
		lo, hi := uint32(r.Start), uint32(r.Stop)
		if hi == 0 {
			hi = lo
		}
		if hi < lo {
			lo, hi = hi, lo
		}
		rs = append(rs, uidRange{lo, hi})
	}
	sort.Slice(rs, func(i, j int) bool { return rs[i].lo < rs[j].lo })
	var out uidSet
	for _, r := range rs {
		if n := len(out); n > 0 && r.lo <= out[n-1].hi+1 {
			if r.hi > out[n-1].hi {
				out[n-1].hi = r.hi
			}
			continue
		}
		out = append(out, r)
	}
	return out
}
