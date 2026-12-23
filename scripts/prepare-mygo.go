//go:build ignore

// Prepare the pinned MyGo dependency with Copied's temporary patches.
// Run from the repository root: go run ./scripts/prepare-mygo.go
package main

import (
	"bytes"
	"crypto/sha256"
	_ "embed"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

const version = "v0.9.2"

// Retain module@version naming: MyGo uses it to locate the published
// SQLite native binary. Only the files below change; native sources stay intact.
const destination = ".mygo-deps/mygo@v0.9.2-copied-v2"
const workspace = "go 1.27.3\n\nuse .\n\nreplace github.com/egoist/mygo v0.9.2 => ./.mygo-deps/mygo@v0.9.2-copied-v2\n"

//go:embed patches/fold-retention_test.go.txt
var regression []byte

//go:embed patches/drag-feedback.go.txt
var dragFeedback []byte

// patch changes a file of the published source, by its hash. Each text it
// replaces is there once.
type patch struct {
	path, hash string
	edits      [][2]string
}

var patches = []patch{
	{"internal/scene/fold.go", "73db5be5d493c62a625f645dfb53a6a2e80337f68df89e5e5f63ff5a51ca3440", [][2]string{{
		"func (f *TranslationFolder) fold(s *Scene) *Scene {\n",
		"func (f *TranslationFolder) fold(s *Scene) *Scene {\n\t// Drop the previous scene even when this one needs no folding.\n\t// Clear before reslicing so shorter scenes cannot retain the tail.\n\tclear(f.ops)\n\tf.ops = f.ops[:0]\n\tf.s = Scene{}\n",
	}}},
	// The data dragged keeps the streams the shell's drag helper gives it,
	// without which the helper shows a blank page for the picture dragged,
	// and dragFeedback chooses the pointer.
	{"internal/windows/surface_drag.go", "5f303aa5d877f679d964acf3f665b20e575df7c3238bd75b1deaa12faee46d4e", [][2]string{
		{"return dragDefaultCursors })", "return dragFeedback(effect) })"},
		{
			"if m, ok := d.extra[f.Format]; ok {\n",
			"if m, ok := d.extra[f.Format]; ok {\n\t\t\t\tif m.Tymed == tymedStream && f.Tymed&tymedStream != 0 {\n\t\t\t\t\taddRef(m.Handle)\n\t\t\t\t\t*(*stgMedium)(native(medium)) = stgMedium{Tymed: tymedStream, Handle: m.Handle}\n\t\t\t\t\treturn sOK\n\t\t\t\t}\n\t\t\t\tif m.Tymed != tymedHGlobal {\n\t\t\t\t\treturn dvFormatEtc\n\t\t\t\t}\n",
		},
		{"f.Tymed&tymedHGlobal != 0 && d.extra[f.Format].Handle != 0", "f.Tymed&d.extra[f.Format].Tymed != 0 && d.extra[f.Format].Handle != 0"},
		{"|| m.Tymed != tymedHGlobal {", "|| m.Tymed != tymedHGlobal && m.Tymed != tymedStream {"},
		{
			"if owned == 0 {\n",
			"if owned == 0 && m.Tymed == tymedStream {\n\t\t\t\taddRef(m.Handle)\n\t\t\t\tm = stgMedium{Tymed: tymedStream, Handle: m.Handle}\n\t\t\t} else if owned == 0 {\n",
		},
		{
			"if dragObjects[this].providers[f] != nil {\n",
			"if m, ok := dragObjects[this].extra[f]; ok {\n\t\t\t\t\tformat.Tymed = m.Tymed\n\t\t\t\t}\n\t\t\t\tif dragObjects[this].providers[f] != nil {\n",
		},
	}},
}

// apply returns the patched file of the module in dir.
func (p patch) apply(dir string) ([]byte, error) {
	original, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(p.path)))
	if err != nil {
		return nil, err
	}
	if fmt.Sprintf("%x", sha256.Sum256(original)) != p.hash {
		return nil, fmt.Errorf("unexpected MyGo %s; refusing to patch changed source", p.path)
	}
	text := string(original)
	for _, edit := range p.edits {
		if strings.Count(text, edit[0]) != 1 {
			return nil, fmt.Errorf("MyGo %s: %q is not there once", p.path, edit[0])
		}
		text = strings.Replace(text, edit[0], edit[1], 1)
	}
	return []byte(text), nil
}

func main() {
	if err := prepare(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	fmt.Println("MyGo v0.9.2 prepared with the translation-cache retention fix and the drag feedback.")
}

func goJSON(args ...string) ([]byte, error) {
	cmd := exec.Command("go", args...)
	cmd.Env = append(os.Environ(), "GOWORK=off")
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("go %s: %w\n%s", strings.Join(args, " "), err, stderr.String())
	}
	return out, nil
}

func prepare() error {
	if b, err := os.ReadFile("go.work"); err == nil && string(b) != workspace {
		return fmt.Errorf("go.work already exists with different contents; keep your workspace and add the replacement from %s manually", destination)
	} else if err != nil && !os.IsNotExist(err) {
		return err
	}
	out, err := goJSON("list", "-m", "-json", "github.com/egoist/mygo")
	if err != nil {
		return err
	}
	var module struct {
		Version, Dir, Error string
		Replace             *json.RawMessage
	}
	if err := json.Unmarshal(out, &module); err != nil {
		return err
	}
	if module.Version != version || module.Replace != nil {
		return fmt.Errorf("expected unmodified MyGo %s in go.mod; review/remove this temporary patch when upgrading", version)
	}
	out, err = goJSON("mod", "download", "-json", "github.com/egoist/mygo@"+version)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(out, &module); err != nil {
		return err
	}
	if module.Dir == "" || module.Error != "" {
		return fmt.Errorf("download MyGo: %s", module.Error)
	}
	files := map[string][]byte{
		"internal/scene/copied_fold_retention_test.go": regression,
		"internal/windows/copied_drag_feedback.go":     dragFeedback,
	}
	for _, p := range patches {
		if files[p.path], err = p.apply(module.Dir); err != nil {
			return err
		}
	}
	if _, err := os.Stat(destination); err == nil {
		for path, want := range files {
			if got, err := os.ReadFile(filepath.Join(destination, filepath.FromSlash(path))); err != nil || !bytes.Equal(got, want) {
				return fmt.Errorf("%s differs from the expected generated dependency; move it aside and rerun", destination)
			}
		}
	} else if !os.IsNotExist(err) {
		return err
	} else {
		if err := os.MkdirAll(".mygo-deps", 0755); err != nil {
			return err
		}
		temp, err := os.MkdirTemp(".mygo-deps", "prepare-")
		if err != nil {
			return err
		}
		defer os.RemoveAll(temp)
		if err := os.CopyFS(temp, os.DirFS(module.Dir)); err != nil {
			return err
		}
		for path, data := range files {
			if err := os.WriteFile(filepath.Join(temp, filepath.FromSlash(path)), data, 0644); err != nil {
				return err
			}
		}
		if err := os.Rename(temp, destination); err != nil {
			return err
		}
	}
	// Keep an existing user workspace intact; only create our own exact file.
	if _, err := os.Stat("go.work"); os.IsNotExist(err) {
		return os.WriteFile("go.work", []byte(workspace), 0644)
	} else {
		return err
	}
}
