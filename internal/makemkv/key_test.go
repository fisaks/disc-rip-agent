package makemkv

import "testing"

type fakeStore struct {
	value string
	found bool
	sets  int
}

func (f *fakeStore) Get() (string, bool, error) { return f.value, f.found, nil }
func (f *fakeStore) Set(key string) error {
	f.value, f.found = key, true
	f.sets++
	return nil
}

func TestApplyKey(t *testing.T) {
	tests := []struct {
		name  string
		store fakeStore
		key   string
		sets  int
		want  string
	}{
		{"missing", fakeStore{}, "T-new", 1, "T-new"},
		{"different", fakeStore{value: "T-old", found: true}, "T-new", 1, "T-new"},
		{"same", fakeStore{value: "T-new", found: true}, "T-new", 0, "T-new"},
		{"empty leaves alone", fakeStore{value: "T-old", found: true}, "", 0, "T-old"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if err := ApplyKey(&tt.store, tt.key); err != nil {
				t.Fatal(err)
			}
			if tt.store.sets != tt.sets || tt.store.value != tt.want {
				t.Errorf("sets=%d value=%q, want sets=%d value=%q", tt.store.sets, tt.store.value, tt.sets, tt.want)
			}
		})
	}
}

// The output MakeMKV 2.0.0 gave on Windows with a bad key (2026-12-05).
const badKeyOutput = `MSG:1005,0,1,"MakeMKV v2.0.0 win(x64-release) started","%1 started","MakeMKV v2.0.0 win(x64-release)"
MSG:5020,516,0,"The stored activation key is invalid. I guess someone tampered with settings...","x"
MSG:5021,131332,1,"This application version is too old.","x","https://www.makemkv.com/"
`

func TestKeyError(t *testing.T) {
	if err := keyError(badKeyOutput); err != ErrKey {
		t.Errorf("bad key output: got %v", err)
	}
	if err := keyError(`MSG:5021,131332,1,"too old"`); err != ErrKey {
		t.Errorf("expired: got %v", err)
	}
	if err := keyError("MSG:1005,0,1,\"started\"\nDRV:0,2,999,12,\"BD\",\"disc\",\"D:\"\n"); err != nil {
		t.Errorf("good output: got %v", err)
	}
	if _, err := driveIndexFromOutput(badKeyOutput, "D:"); err != ErrKey {
		t.Errorf("drive lookup: got %v", err)
	}
}
