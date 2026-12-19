// Package keykeep keeps the data keys devices sent to unlock zero-access users
// (vault.Unlock) across restarts of the Hub process, so an update or a service
// restart doesn't lock everyone out until a device unlocks again.
//
// Under systemd (FileDescriptorStoreMax=, FileDescriptorStorePreserve=yes,
// NotifyAccess=main) the Hub hands systemd an in-memory file (memfd) with the
// unlocked keys, sealed with the Hub's master key; systemd passes it back when
// the Hub starts again. Nothing touches the disk and a reboot clears it, which
// locks the data again as before. Whoever controls the server could read the
// keys from the running Hub's memory anyway, so this adds no access that
// wasn't there. Elsewhere (no systemd, other systems) it does nothing.
package keykeep

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"sync"

	"postern/hub/internal/vault"
)

// FDName names the stored file in systemd's file descriptor store.
const FDName = "postern-unlocked-keys"

const aad = "fdstore-unlocked-keys-v1"

// Store keeps one named blob for the next start of the process.
type Store interface {
	Take(name string) ([]byte, error) // nil when nothing was kept
	Put(name string, data []byte) error
	Remove(name string) error
}

// Keeper saves the unlocked keys whenever a user is unlocked.
type Keeper struct {
	v   *vault.Vault
	log *slog.Logger
	st  Store // nil: nothing is kept
	mu  sync.Mutex
}

type blob struct {
	Keys map[string][]byte `json:"keys"`
}

// New returns a Keeper for v. Start it with Restore, then Watch.
func New(v *vault.Vault, log *slog.Logger) *Keeper {
	var st Store
	if supported() {
		st = systemdStore{}
	}
	return NewWith(v, log, st)
}

// NewWith is New with another Store (tests).
func NewWith(v *vault.Vault, log *slog.Logger, st Store) *Keeper {
	return &Keeper{v: v, log: log.With("subsystem", "keykeep"), st: st}
}

// Restore unlocks the users whose keys systemd handed back. Returns how many.
func (k *Keeper) Restore(ctx context.Context) int {
	if k.st == nil {
		return 0
	}
	data, err := k.st.Take(FDName)
	if err != nil {
		k.log.Warn("reading the kept keys failed", "err", err)
		return 0
	}
	if data == nil {
		return 0
	}
	plain, err := k.v.OpenHub(data, aad)
	if err != nil {
		k.log.Warn("the kept keys don't open with this Hub's key")
		return 0
	}
	var b blob
	if err := json.Unmarshal(plain, &b); err != nil {
		return 0
	}
	n := 0
	for user, key := range b.Keys {
		if err := k.v.Unlock(ctx, user, key); err != nil {
			// Deleted user, or the key changed meanwhile: that user unlocks from a device again.
			if !errors.Is(err, vault.ErrNoUserKey) && !errors.Is(err, vault.ErrDecrypt) {
				k.log.Warn("restoring a kept key failed", "user", user, "err", err)
			}
			continue
		}
		n++
	}
	if n > 0 {
		k.log.Info("kept keys restored: data stays unlocked across the restart", "users", n)
	}
	return n
}

// Watch saves the keys after every unlock. Call after Restore.
func (k *Keeper) Watch(ctx context.Context) {
	if k.st == nil {
		return
	}
	k.v.OnUnlock(func(string) { k.Save(ctx) })
	k.Save(ctx) // what Restore unlocked (or nothing): the store matches the vault
}

// Save hands systemd the current set of unlocked keys (replacing the earlier one).
func (k *Keeper) Save(ctx context.Context) {
	if k.st == nil {
		return
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	keys := map[string][]byte{}
	for user, key := range k.v.UnlockedKeys() {
		// Only keys a device had to send: keys the master key opens need no keeping.
		if mode, err := k.v.WrapMode(ctx, nil, user); err == nil && mode == vault.WrapAccount {
			keys[user] = key
		}
	}
	if len(keys) == 0 {
		if err := k.st.Remove(FDName); err != nil {
			k.log.Warn("clearing the kept keys failed", "err", err)
		}
		return
	}
	plain, err := json.Marshal(blob{Keys: keys})
	if err != nil {
		return
	}
	sealed, err := k.v.SealHub(plain, aad)
	clear(plain)
	if err != nil {
		k.log.Warn("sealing the kept keys failed", "err", err)
		return
	}
	if err := k.st.Put(FDName, sealed); err != nil {
		k.log.Warn("keeping the unlocked keys for the next restart failed", "err", err)
	}
}
