package entry

import (
	"crypto/sha256"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"

	"github.com/lurkshark/cue/packages/cue/internal/recipe"
	"github.com/lurkshark/cue/packages/cue/internal/wave"
)

const recipeHelp = `Preview with cue run FILE [--room WAV] --out NEW_DIR or use - for stdin. Trusted Starlark only (8192 bytes, bounded loops, no imports or file access). Example for a 9-frame take and at least 5 room frames:
for n in [2, 3, 5]:
    option(n, take(0,3), room(0,n), take(3,9))
Use up to six unique labels (text or integer) and 1–16 clips per option. Use each file's source frames, exclusive end. Supply mono or stereo 24 or 48 kHz PCM16 up to 32 MiB each. Listen for clicks at hard joins. Output is 48 kHz stereo, up to 60 seconds per option.`

type audition struct {
	ID string `json:"id,omitempty"`
	recipe.Option
	Path   string `json:"path,omitempty"`
	Digest string `json:"sha256"`
}

type batch struct {
	Project  string     `json:"project"`
	Revision string     `json:"revision"`
	IssueID  string     `json:"issue_id"`
	Take     string     `json:"take_sha256"`
	Room     string     `json:"room_sha256,omitempty"`
	Script   string     `json:"script_sha256"`
	Options  []audition `json:"options"`
}

func hash(data []byte) string { return fmt.Sprintf("%x", sha256.Sum256(data)) }

func readScript(file string, in io.Reader) ([]byte, *diagnostic) {
	problem := &diagnostic{"INVALID_RECIPE", "Supply a readable Starlark file or - for stdin."}
	if file != "-" {
		f, d := openAudio(file)
		if d != nil {
			return nil, problem
		}
		defer f.Close()
		in = f
	}
	if in == nil {
		return nil, problem
	}
	data, err := io.ReadAll(io.LimitReader(in, recipe.MaxBytes+1))
	if err != nil {
		return nil, problem
	}
	return data, nil
}

func readSource(f *os.File) (*wave.Source, *diagnostic) {
	defer f.Close()
	const limit = 32 << 20
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil || len(data) > limit {
		return nil, &diagnostic{"AUDIO_UNREADABLE", "Choose a readable WAV up to 32 MiB."}
	}
	w, err := wave.Decode(data)
	if err != nil {
		return nil, &diagnostic{"INVALID_AUDIO", "Editing requires a nonempty 24 or 48 kHz mono or stereo PCM16 WAV."}
	}
	return w, nil
}

func (p *project) rawSource() (*wave.Source, *diagnostic) {
	corrupt := &diagnostic{"DAMAGED_TAKE", "Restore the stored performance before rendering."}
	f, err := openStored(p.mediaPath(p.Take.Digest))
	if err != nil {
		return nil, corrupt
	}
	w, d := readSource(f)
	if d != nil {
		return nil, d
	}
	if w.Digest != p.Take.Digest || w.Rate != p.Take.Rate || w.Channels != p.Take.Channels || w.Frames != p.Take.Frames {
		return nil, corrupt
	}
	return w, nil
}

func (p *project) prepare(src []byte, room string) (*batch, wave.Sources, *diagnostic) {
	raw, d := p.rawSource()
	if d != nil {
		return nil, nil, d
	}
	b := &batch{Project: p.ID, Revision: p.Revision, IssueID: p.Issue.ID, Take: raw.Digest, Script: hash(src)}
	sources := wave.Sources{"take": raw}
	if room != "" {
		f, d := openAudio(room)
		if d != nil {
			return nil, nil, d
		}
		bed, d := readSource(f)
		if d != nil {
			return nil, nil, d
		}
		sources["room"] = bed
		b.Room = bed.Digest
	}
	list, err := recipe.Compile(src, sources)
	if err != nil {
		return nil, nil, &diagnostic{"INVALID_RECIPE", err.Error() + ". See cue repair --help."}
	}
	for _, o := range list {
		b.Options = append(b.Options, audition{Option: o})
	}
	return b, sources, nil
}

func (p *project) runRecipe(args []string, in io.Reader) (any, *diagnostic) {
	if p.Issue == nil {
		return nil, &diagnostic{"NO_ISSUE", issueHelp}
	}
	var room, dir string
	propose := len(args) > 0 && args[0] == "--propose"
	if propose {
		args = args[1:]
	} else if len(args) >= 3 && args[len(args)-2] == "--out" {
		dir = args[len(args)-1]
		args = args[:len(args)-2]
	}
	if len(args) == 3 && args[1] == "--room" {
		room = args[2]
		args = args[:1]
	}
	if len(args) != 1 || (!propose && dir == "") {
		return nil, &diagnostic{"USAGE", recipeHelp}
	}
	src, d := readScript(args[0], in)
	if d != nil {
		return nil, d
	}
	b, sources, d := p.prepare(src, room)
	if d != nil {
		return nil, d
	}
	if !propose {
		return b, b.preview(sources, dir)
	}
	f, d := p.freeze(b, sources)
	if d != nil {
		return nil, d
	}
	updated := *p
	updated.Frozen = append(p.Frozen, *f)
	return b, p.save(updated)
}

// Output names are ordinal. Labels from a recipe never become paths.
func (b *batch) preview(sources wave.Sources, dir string) *diagnostic {
	failed := &diagnostic{"EXPORT_FAILED", "Use a new directory in a writable folder with enough space."}
	if err := os.Mkdir(dir, 0700); err != nil {
		if os.IsExist(err) {
			return &diagnostic{"OUTPUT_EXISTS", "Choose a new directory."}
		}
		return failed
	}
	root, err := filepath.EvalSymlinks(dir)
	if err != nil {
		os.Remove(dir)
		return failed
	}
	var created []string
	defer func() {
		if created != nil {
			for _, path := range created {
				os.Remove(path)
			}
			os.Remove(root)
		}
	}()
	created = []string{}
	for i := range b.Options {
		o := &b.Options[i]
		data, err := sources.Render(o.Clips)
		if err != nil {
			return failed
		}
		o.Path = filepath.Join(root, strconv.Itoa(i+1)+".wav")
		o.Digest = hash(data)
		f, err := os.OpenFile(o.Path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
		if err != nil {
			return failed
		}
		created = append(created, o.Path)
		_, err = f.Write(data)
		if f.Close() != nil || err != nil {
			return failed
		}
	}
	created = nil
	return nil
}
