package skills

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestRemoveLockSkillsPreservesOtherRecordsAndFields(t *testing.T) {
	path := filepath.Join(t.TempDir(), "skills-lock.json")
	body := `{
  "version": 1,
  "skills": {
    "old": {"source": "./practices", "sourceType": "local", "computedHash": "old-hash"},
    "keep": {"source": "example/keep", "sourceType": "local", "computedHash": "keep-hash"}
  },
  "dismissed": {"prompt": true}
}
`
	if err := os.WriteFile(path, []byte(body), 0o640); err != nil {
		t.Fatal(err)
	}
	if err := removeLockSkills(path, []lockRemoval{
		{source: filepath.Join(filepath.Dir(path), "practices"), skill: "old"},
		{source: "example/old", skill: "keep"},
	}); err != nil {
		t.Fatal(err)
	}

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var document map[string]json.RawMessage
	if err := json.Unmarshal(data, &document); err != nil {
		t.Fatal(err)
	}
	var records map[string]json.RawMessage
	if err := json.Unmarshal(document["skills"], &records); err != nil {
		t.Fatal(err)
	}
	if _, found := records["old"]; found {
		t.Fatal("old lock record must be removed")
	}
	var keep struct {
		ComputedHash string `json:"computedHash"`
	}
	if err := json.Unmarshal(records["keep"], &keep); err != nil {
		t.Fatal(err)
	}
	var dismissed struct {
		Prompt bool `json:"prompt"`
	}
	if err := json.Unmarshal(document["dismissed"], &dismissed); err != nil {
		t.Fatal(err)
	}
	if keep.ComputedHash != "keep-hash" || !dismissed.Prompt {
		t.Fatalf("unrelated lock fields changed: %s", data)
	}
	if st, err := os.Stat(path); err != nil || st.Mode().Perm() != 0o640 {
		t.Fatalf("lock mode changed: stat=%v err=%v", st, err)
	}
}
