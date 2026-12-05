package makemkv

import "log"

// KeyStore is where MakeMKV keeps its registration key. On Windows it is the registry; a test gives its own.
type KeyStore interface {
	// Get returns the key, and false when there is none.
	Get() (string, bool, error)
	Set(key string) error
}

// ApplyKey makes key the registration key of MakeMKV, writing only when it differs. It never logs the key. An empty key leaves MakeMKV alone.
func ApplyKey(store KeyStore, key string) error {
	if key == "" {
		return nil
	}
	current, found, err := store.Get()
	if err != nil {
		return err
	}
	if found && current == key {
		return nil
	}
	if err := store.Set(key); err != nil {
		return err
	}
	log.Printf("makemkv key updated")
	return nil
}
