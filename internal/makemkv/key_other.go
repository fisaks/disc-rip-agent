//go:build !windows

package makemkv

type noStore struct{}

// RegistryKeyStore does nothing off Windows: MakeMKV keeps its key in a file there, and the agent does not touch it.
func RegistryKeyStore() KeyStore { return noStore{} }

func (noStore) Get() (string, bool, error) { return "", true, nil }
func (noStore) Set(string) error           { return nil }
