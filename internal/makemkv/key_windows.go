package makemkv

import "golang.org/x/sys/windows/registry"

const keyPath = `Software\MakeMKV`
const keyValue = "app_Key"

type registryStore struct{}

// RegistryKeyStore is the key of the MakeMKV of the current user: HKCU\Software\MakeMKV, value app_Key (REG_SZ), for both an own and an installed MakeMKV.
func RegistryKeyStore() KeyStore { return registryStore{} }

func (registryStore) Get() (string, bool, error) {
	k, err := registry.OpenKey(registry.CURRENT_USER, keyPath, registry.QUERY_VALUE)
	if err == registry.ErrNotExist {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	defer k.Close()
	value, _, err := k.GetStringValue(keyValue)
	if err == registry.ErrNotExist {
		return "", false, nil
	}
	return value, err == nil, err
}

func (registryStore) Set(key string) error {
	k, _, err := registry.CreateKey(registry.CURRENT_USER, keyPath, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()
	return k.SetStringValue(keyValue, key)
}
