//go:build !linux

package keykeep

func supported() bool { return false }

type systemdStore struct{}

func (systemdStore) Take(string) ([]byte, error) { return nil, nil }
func (systemdStore) Put(string, []byte) error    { return nil }
func (systemdStore) Remove(string) error         { return nil }
