package evals_test

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"math"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/lurkshark/cue/packages/audio"
)

type listeningRange struct {
	StartMS    int `json:"start_ms"`
	EndMS      int `json:"end_ms"`
	StartFrame int `json:"start_frame"`
	EndFrame   int `json:"end_frame"`
}

type listeningAudio struct {
	listeningRange
	ID, URL, Label, Stage, Mix string
	AudioURL                   string `json:"audio_url"`
	Source                     json.RawMessage
	Range                      *listeningRange
	Segments                   []listeningSegment
}

func (a listeningAudio) span() listeningRange {
	if a.Range != nil {
		return *a.Range
	}
	return a.listeningRange
}

func (a listeningAudio) playbackURL() string {
	if a.URL != "" {
		return a.URL
	}
	return a.AudioURL
}

type listeningPage struct {
	listeningAudio
	Audio       listeningAudio
	Page, Pages int
	Cues        json.RawMessage
	CueIDs      []string `json:"cue_ids"`
}

func decodeListeningPage(t *testing.T, result commandResult) listeningPage {
	t.Helper()
	// The page and the playable entry may carry the same source coordinates.
	var page listeningPage
	page.listeningAudio = successJSON[listeningAudio](t, result)
	var fields struct {
		Audio       listeningAudio
		Page, Pages int
		Cues        json.RawMessage
		CueIDs      []string `json:"cue_ids"`
	}
	requireOK(t, json.Unmarshal(result.body, &fields))
	page.Audio, page.Page, page.Pages, page.Cues, page.CueIDs = fields.Audio, fields.Page, fields.Pages, fields.Cues, fields.CueIDs
	if page.Audio.Label == "" {
		page.Audio.Label = page.Label
	}
	if page.Audio.Stage == "" {
		page.Audio.Stage = page.Stage
	}
	if len(page.Audio.Source) == 0 {
		page.Audio.Source = page.Source
	}
	if page.Audio.span().EndFrame == 0 && page.Audio.span().EndMS == 0 {
		page.Audio.listeningRange, page.Audio.Range = page.listeningRange, page.Range
	}
	if page.Audio.Mix == "" {
		page.Audio.Mix = page.Mix
	}
	if page.Audio.playbackURL() == "" {
		page.Audio.URL = page.playbackURL()
	}
	if page.Audio.ID == "" {
		page.Audio.ID = page.ID
	}
	return page
}

func assertListeningEntry(t *testing.T, got listeningAudio, want listeningRange, source string) {
	t.Helper()
	if strings.TrimSpace(got.ID) == "" || strings.TrimSpace(got.Label) == "" || strings.TrimSpace(got.Stage) == "" || got.span() != want || len(got.Source) == 0 || bytes.Equal(got.Source, []byte("null")) {
		t.Fatalf("playback entry must identify the audio, label, stage, exact range and source, got %+v with range %+v and source %s, want range %+v", got, got.span(), got.Source, want)
	}
	if source != "" && !containsExactValue(got.Source, source) {
		t.Errorf("playback source %s does not identify %q", got.Source, source)
	}
	playbackPath(t, got)
}

func containsExactValue(raw json.RawMessage, want string) bool {
	var value any
	if json.Unmarshal(raw, &value) != nil {
		return false
	}
	return containsValue(value, want)
}

func containsValue(value any, want string) bool {
	switch item := value.(type) {
	case string:
		return item == want
	case []any:
		return slices.ContainsFunc(item, func(child any) bool { return containsValue(child, want) })
	case map[string]any:
		for _, child := range item {
			if containsValue(child, want) {
				return true
			}
		}
	}
	return false
}

func playbackPath(t *testing.T, entry listeningAudio) string {
	t.Helper()
	uri, err := url.Parse(entry.playbackURL())
	requireOK(t, err)
	if uri.Scheme != "file" || uri.Host != "" && uri.Host != "localhost" || !filepath.IsAbs(uri.Path) {
		t.Fatalf("expected a usable absolute file URL, got %q", entry.playbackURL())
	}
	return filepath.FromSlash(uri.Path)
}

type listeningWAV struct {
	Rate, Channels int
	PCM            []int16
}

func playbackWAV(t *testing.T, entry listeningAudio) listeningWAV {
	t.Helper()
	data, err := os.ReadFile(playbackPath(t, entry))
	requireOK(t, err)
	if len(data) < 12 || string(data[:4]) != "RIFF" || string(data[8:12]) != "WAVE" || int(binary.LittleEndian.Uint32(data[4:8])) != len(data)-8 {
		t.Fatal("playback file is not a complete RIFF WAV")
	}
	var wav listeningWAV
	var payload []byte
	for rest := data[12:]; len(rest) >= 8; {
		size := int(binary.LittleEndian.Uint32(rest[4:8]))
		padded := size + size%2
		if padded > len(rest)-8 {
			t.Fatal("truncated WAV chunk")
		}
		chunk := rest[8 : 8+size]
		switch string(rest[:4]) {
		case "fmt ":
			if size < 16 || binary.LittleEndian.Uint16(chunk) != 1 || binary.LittleEndian.Uint16(chunk[14:]) != 16 {
				t.Fatal("playback WAV must use PCM16")
			}
			wav.Channels = int(binary.LittleEndian.Uint16(chunk[2:]))
			wav.Rate = int(binary.LittleEndian.Uint32(chunk[4:]))
		case "data":
			payload = chunk
		}
		rest = rest[8+padded:]
	}
	if wav.Rate == 0 || wav.Channels == 0 || len(payload) == 0 || len(payload)%(wav.Channels*2) != 0 {
		t.Fatalf("playback has invalid WAV properties: rate %d, channels %d, data size %d", wav.Rate, wav.Channels, len(payload))
	}
	wav.PCM = make([]int16, len(payload)/2)
	for index := range wav.PCM {
		wav.PCM[index] = int16(binary.LittleEndian.Uint16(payload[2*index:]))
	}
	return wav
}

func writeListeningSignal(t *testing.T, dir, name string, rate, channels, frames int, sample func(frame, channel int) int16) string {
	t.Helper()
	data := make([]byte, 44+2*frames*channels)
	copy(data, recordingWAVHeader(rate, channels, frames))
	for frame := range frames {
		for channel := range channels {
			binary.LittleEndian.PutUint16(data[44+2*(frame*channels+channel):], uint16(sample(frame, channel)))
		}
	}
	return writeScriptInput(t, dir, name, data)
}

func listeningCache(t *testing.T) string {
	t.Helper()
	path := t.TempDir()
	t.Setenv("XDG_CACHE_HOME", path)
	return path
}

func listenAt(t *testing.T, root string, now time.Time, ref string, flags ...string) listeningPage {
	t.Helper()
	args := append([]string{"listen", ref}, flags...)
	return decodeListeningPage(t, callScript(t, root, "", now, "", args...))
}

func clipRange(start, end int) listeningRange {
	return listeningRange{StartMS: start, EndMS: end, StartFrame: 48 * start, EndFrame: 48 * end}
}

func assertWAVShape(t *testing.T, wav listeningWAV, rate, channels, frames int) {
	t.Helper()
	if wav.Rate != rate || wav.Channels != channels || len(wav.PCM) != channels*frames {
		t.Fatalf("got %d Hz with %d channels and %d samples, want %d Hz with %d channels and %d frames", wav.Rate, wav.Channels, len(wav.PCM), rate, channels, frames)
	}
}

func assertSamples(t *testing.T, got, want []int16) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("got %d samples, want %d", len(got), len(want))
	}
	for i, sample := range got {
		if sample != want[i] {
			t.Fatalf("sample %d = %d, want %d", i, sample, want[i])
		}
	}
}

func Test_CUE_454_ListenCommandIsListed(t *testing.T) {
	assertScriptCommandListed(t, "listen")
}

func Test_CUE_454_LooseWindowUsesHalfOpenBounds(t *testing.T) {
	listeningCache(t)
	outside := t.TempDir()
	t.Chdir(outside)
	sample := func(frame, channel int) int16 { return int16(400 + frame*2 + channel) }
	name := writeListeningSignal(t, outside, "loose signal.wav", 48000, 2, 193, sample)
	ref := filepath.Base(name)
	page := listenAt(t, "", previewTime, ref, "--start", "1", "--end", "3", "--stereo")
	assertListeningEntry(t, page.Audio, clipRange(1, 3), name)
	if page.Page != 1 || page.Pages != 1 {
		t.Errorf("single range must be page 1 of 1, got %d of %d", page.Page, page.Pages)
	}
	wav := playbackWAV(t, page.Audio)
	assertWAVShape(t, wav, 48000, 2, 96)
	want := make([]int16, 192)
	for i := range want {
		want[i] = sample(48+i/2, i%2)
	}
	assertSamples(t, wav.PCM, want)
	last := listenAt(t, "", previewTime, ref, "--start", "4", "--end", "5", "--stereo")
	assertListeningEntry(t, last.Audio, listeningRange{StartMS: 4, EndMS: 5, StartFrame: 192, EndFrame: 193}, name)
	assertSamples(t, playbackWAV(t, last.Audio).PCM, []int16{sample(192, 0), sample(192, 1)})
	for _, pair := range [][2]string{{"-1", "1"}, {"0", "6"}, {"3", "3"}, {"4", "2"}, {"5", "6"}} {
		bad := callScript(t, "", "", previewTime, "", "listen", ref, "--start", pair[0], "--end", pair[1])
		scriptFailure(t, bad, "")
	}
}

func Test_CUE_454_NativeBoundaryRoundsUp(t *testing.T) {
	listeningCache(t)
	dir := t.TempDir()
	t.Chdir(dir)
	path := writeListeningSignal(t, dir, "native.wav", 44100, 1, 441, func(frame, _ int) int16 { return int16(frame) })
	page := listenAt(t, "", previewTime, path, "--start", "1", "--end", "2")
	assertListeningEntry(t, page.Audio, listeningRange{StartMS: 1, EndMS: 2, StartFrame: 45, EndFrame: 89}, path)
}

func Test_CUE_454_TakeSoundAndSceneUseTheirCurrentSources(t *testing.T) {
	listeningCache(t)
	root := recordingProject(t, "integrated-scene@2", `
scene.pause(10, id="in-window", at_ms=10)
scene.pause(10, id="at-end", at_ms=20)
scene.pause(10, id="later", at_ms=80)`)
	first, _ := recordingWAV(t, t.TempDir(), "first.wav", 2, 4800, 700)
	second, _ := recordingWAV(t, t.TempDir(), "second.wav", 2, 4800, 2300)
	commitRecording(t, root, "07", "performance", "first", first)
	commitRecording(t, root, "07", "performance", "second", second)
	commitIntake(t, root, `project.add_sound("bell", project.take("first").audio)`, "Keep first audio as a reusable sound")
	want := playbackWAV(t, listenAt(t, root, previewTime, "take:first", "--stereo", "--start", "10", "--end", "20").Audio)
	for _, ref := range []string{"take:first", "sound:bell", "scene:07"} {
		page := listenAt(t, root, previewTime, ref, "--stereo", "--start", "10", "--end", "20")
		source := ref
		if ref == "scene:07" {
			hasCue := func(id string) bool {
				return slices.Contains(page.CueIDs, id) || containsExactValue(page.Cues, id) || containsExactValue(page.Cues, "cue:"+id)
			}
			if !hasCue("in-window") || hasCue("at-end") || hasCue("later") {
				t.Errorf("page must identify its in-range cue and exclude cues at or beyond the end, got %s and %v", page.Cues, page.CueIDs)
			}
			source = ""
		}
		assertListeningEntry(t, page.Audio, clipRange(10, 20), source)
		assertSamples(t, playbackWAV(t, page.Audio).PCM, want.PCM)
	}
	commitIntake(t, root, authoringScene+`.select_take("performance", project.take("second"))`, "Select the alternate performance")
	current := listenAt(t, root, previewTime, "scene:07", "--stereo")
	selected := listenAt(t, root, previewTime, "take:second", "--stereo")
	assertSamples(t, playbackWAV(t, current.Audio).PCM, playbackWAV(t, selected.Audio).PCM)
}

func Test_CUE_455_MonoStereoAndCancellationKeepLevels(t *testing.T) {
	listeningCache(t)
	dir := t.TempDir()
	t.Chdir(dir)
	for _, test := range []struct {
		label       string
		left, right int16
		want        int16
		stronger    string
	}{
		{"average", 2400, 1200, 1800, ""},
		{"left", 6200, -6000, 6200, "left"},
		{"right", -4100, 4400, 4400, "right"},
	} {
		t.Run(test.label, func(t *testing.T) {
			path := writeListeningSignal(t, dir, test.label+".wav", 48000, 2, 4800, func(_, channel int) int16 {
				return [2]int16{test.left, test.right}[channel]
			})
			page := listenAt(t, "", previewTime, path)
			wav := playbackWAV(t, page.Audio)
			assertWAVShape(t, wav, 16000, 1, 1600)
			for _, sample := range wav.PCM[160:1440] {
				if math.Abs(float64(sample-test.want)) > 1 {
					t.Fatalf("mono sample = %d, want unchanged level %d", sample, test.want)
				}
			}
			if test.stronger != "" && !strings.Contains(strings.ToLower(page.Audio.Mix), test.stronger) {
				t.Errorf("mono cancellation must say it used the %s channel, got %q", test.stronger, page.Audio.Mix)
			}
			stereo := playbackWAV(t, listenAt(t, "", previewTime, path, "--stereo").Audio)
			assertWAVShape(t, stereo, 48000, 2, 4800)
			for i := range 4800 {
				if stereo.PCM[2*i] != test.left || stereo.PCM[2*i+1] != test.right {
					t.Fatalf("stereo frame %d = %v, want %d/%d", i, stereo.PCM[2*i:2*i+2], test.left, test.right)
				}
			}
		})
	}
	mono := writeListeningSignal(t, dir, "mono.wav", 48000, 1, 20*48000+1, func(frame, _ int) int16 { return int16(1100 + frame%19) })
	compact := playbackWAV(t, listenAt(t, "", previewTime, mono).Audio)
	assertWAVShape(t, compact, 16000, 1, 20*16000)
	stereo := playbackWAV(t, listenAt(t, "", previewTime, mono, "--stereo").Audio)
	assertWAVShape(t, stereo, 48000, 2, 3500*48)
	for frame := range 3500 * 48 {
		want := int16(1100 + frame%19)
		if stereo.PCM[2*frame] != want || stereo.PCM[2*frame+1] != want {
			t.Fatalf("mono was not duplicated at frame %d", frame)
		}
	}
}

func Test_CUE_456_PageCoverageCapsOverlapAndRepair(t *testing.T) {
	listeningCache(t)
	dir := t.TempDir()
	t.Chdir(dir)
	for _, test := range []struct {
		name        string
		capMS, rate int
		channels    int
		flags       []string
	}{
		{"mono", 20000, 16000, 1, nil},
		{"stereo", 3500, 48000, 2, []string{"--stereo"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			const overlapMS = 2000
			step := test.capMS - overlapMS
			frames := 48*(test.capMS+step) + 1
			path := writeListeningSignal(t, dir, test.name+" long.wav", 48000, 1, frames, func(frame, _ int) int16 { return int16(1000 + frame%137) })
			var prev listeningPage
			var total int
			for _, number := range []int{2, 1, 3} {
				flags := append(slices.Clone(test.flags), "--page", strconv.Itoa(number))
				page := listenAt(t, "", previewTime, path, flags...)
				start := (number - 1) * step
				endFrame := min(frames, 48*(start+test.capMS))
				endMS := (endFrame + 47) / 48
				assertListeningEntry(t, page.Audio, listeningRange{start, endMS, 48 * start, endFrame}, path)
				if page.Page != number || page.Pages != 3 {
					t.Fatalf("page numbering = %d of %d, want %d of 3", page.Page, page.Pages, number)
				}
				wav := playbackWAV(t, page.Audio)
				expectedFrames := (endFrame-48*start)*(test.rate/1000) + 47
				assertWAVShape(t, wav, test.rate, test.channels, expectedFrames/48)
				if test.name == "stereo" && number == 3 {
					last := int16(1000 + (frames-1)%137)
					assertSamples(t, wav.PCM[len(wav.PCM)-2:], []int16{last, last})
				}
				total += len(wav.PCM) / test.channels
				if number == 2 {
					prev = page
				}
			}
			if got := total - 2*overlapMS*(test.rate/1000); got != (frames*(test.rate/1000)+47)/48 {
				t.Errorf("pages cover %d output frames without overlaps", got)
			}
			flags := append(slices.Clone(test.flags), "--page", "4")
			scriptFailure(t, callScript(t, "", "", previewTime, "", append([]string{"listen", path}, flags...)...), "")
			want := playbackWAV(t, prev.Audio)
			requireOK(t, os.WriteFile(playbackPath(t, prev.Audio), []byte("damaged playback"), 0o600))
			flags = append(slices.Clone(test.flags), "--page", "2")
			again := decodeListeningPage(t, callInNewProcess(t, "", previewTime.Add(time.Second), append([]string{"listen", path}, flags...)...))
			if again.Page != prev.Page || again.Pages != prev.Pages || again.Audio.span() != prev.Audio.span() {
				t.Errorf("refetch changed page numbering or boundaries: %+v then %+v", prev, again)
			}
			assertSamples(t, playbackWAV(t, again.Audio).PCM, want.PCM)
		})
	}
}

func Test_CUE_460_PagedConversionMatchesSingleRangeAtFractionalRate(t *testing.T) {
	listeningCache(t)
	dir := t.TempDir()
	t.Chdir(dir)
	const rate, startMS, endMS = 44100, 13, 21245
	sample := func(frame, _ int) int16 {
		return int16(math.Round(8300*math.Sin(float64(frame)*0.271) + 1900*math.Cos(float64(frame)*0.419)))
	}
	path := writeListeningSignal(t, dir, "fractional.wav", rate, 1, 22*rate, sample)
	start, end := (startMS*rate+999)/1000, (endMS*rate+999)/1000
	for _, test := range []struct {
		name           string
		rate, channels int
		flags          []string
	}{{"mono", 16000, 1, nil}, {"stereo", 48000, 2, []string{"--stereo"}}} {
		t.Run(test.name, func(t *testing.T) {
			outputFrames, err := audio.OutputFrames(rate, int64(test.rate), int64(end-start))
			requireOK(t, err)
			converted, err := audio.Resample(rate, int64(test.rate), int64(end-start), 0, outputFrames, func(first int64, output []float64) error {
				for i := range output {
					output[i] = float64(sample(start+int(first)+i, 0))
				}
				return nil
			})
			requireOK(t, err)
			var joined, previous []int16
			for number := 1; ; number++ {
				flags := append(slices.Clone(test.flags), "--start", strconv.Itoa(startMS), "--end", strconv.Itoa(endMS), "--page", strconv.Itoa(number))
				page := listenAt(t, "", previewTime, path, flags...)
				wav := playbackWAV(t, page.Audio)
				skip := 0
				if number > 1 {
					// Use the common output clock to locate the same source frames in both pages.
					pageOffset, err := audio.OutputFrames(rate, int64(test.rate), int64(page.Audio.span().StartFrame-start))
					requireOK(t, err)
					skip = len(joined) - int(pageOffset)*test.channels
					if skip <= 0 || skip >= len(wav.PCM) || skip > len(previous) {
						t.Fatalf("invalid overlap of %d samples for page %d", skip, number)
					}
					assertSamples(t, wav.PCM[:skip], previous[len(previous)-skip:])
				}
				joined = append(joined, wav.PCM[skip:]...)
				previous = wav.PCM
				if number == page.Pages {
					break
				}
				if page.Page != number || number > 30 {
					t.Fatalf("page sequence failed to terminate: %+v", page)
				}
			}
			if len(joined) != len(converted)*test.channels {
				t.Fatalf("joined %d samples, want %d from a single conversion", len(joined), len(converted)*test.channels)
			}
			for i, got := range joined {
				want := math.Round(converted[i/test.channels])
				if math.Abs(float64(got)-want) > 1 {
					t.Fatalf("joined sample %d = %d, continuous conversion = %.0f", i, got, want)
				}
			}
		})
	}
}

func Test_CUE_460_MonoFallbackUsesOnlyTheRequestedPage(t *testing.T) {
	listeningCache(t)
	dir := t.TempDir()
	t.Chdir(dir)
	for _, test := range []struct {
		name       string
		competitor int16
	}{{"average_then_right", 13000}, {"left_then_right", -19000}} {
		t.Run(test.name, func(t *testing.T) {
			path := writeListeningSignal(t, dir, test.name+".wav", 48000, 2, 40*48000, func(frame, channel int) int16 {
				if frame < 18*48000 {
					return [2]int16{21500, test.competitor}[channel]
				}
				return [2]int16{-5400, 5800}[channel]
			})
			page := listenAt(t, "", previewTime, path, "--page", "2")
			if !strings.Contains(strings.ToLower(page.Audio.Mix), "right") {
				t.Errorf("second page must report using its stronger right channel, got %q", page.Audio.Mix)
			}
			wav := playbackWAV(t, page.Audio)
			assertWAVShape(t, wav, 16000, 1, 20*16000)
			for _, index := range []int{1600, 8 * 16000, 19 * 16000} {
				if math.Abs(float64(wav.PCM[index]-5800)) > 1 {
					t.Errorf("page 2 sample %d = %d, want stronger channel at 5800", index, wav.PCM[index])
				}
			}
		})
	}
}

func Test_CUE_461_PlaybackReuseRefreshAndCleanupArePrivateToCue(t *testing.T) {
	cache := listeningCache(t)
	dir := t.TempDir()
	t.Chdir(dir)
	path, source := recordingWAV(t, dir, "source.wav", 2, 9600, 1900)
	stale := listenAt(t, "", previewTime, path, "--start", "20", "--end", "30")
	fresh := listenAt(t, "", previewTime, path, "--start", "40", "--end", "50")
	freshPath := playbackPath(t, fresh.Audio)
	stalePath := playbackPath(t, stale.Audio)
	want, err := os.ReadFile(freshPath)
	requireOK(t, err)
	unrelated := []byte("caller-owned file, never generated by Cue")
	sentinels := []string{writeScriptInput(t, cache, "unrelated.wav", unrelated), writeScriptInput(t, filepath.Dir(freshPath), "caller audio.wav", unrelated)}
	for _, path := range sentinels {
		requireOK(t, os.Chtimes(path, previewTime, previewTime))
	}
	refetch := decodeListeningPage(t, callInNewProcess(t, "", previewTime.Add(50*time.Minute), "listen", path, "--start", "40", "--end", "50"))
	if refetch.Audio.playbackURL() != fresh.Audio.playbackURL() {
		t.Errorf("the same audio must reuse its URL, got %q then %q", fresh.Audio.playbackURL(), refetch.Audio.playbackURL())
	}
	listenAt(t, "", previewTime.Add(109*time.Minute), path, "--start", "60", "--end", "70")
	got, err := os.ReadFile(freshPath)
	requireOK(t, err)
	if !bytes.Equal(got, want) {
		t.Error("unrelated playback changed a WAV whose one-hour retention was renewed")
	}
	listenAt(t, "", previewTime.Add(365*24*time.Hour), path, "--start", "80", "--end", "90")
	for _, expired := range []string{freshPath, stalePath} {
		if _, err := os.Stat(expired); !os.IsNotExist(err) {
			t.Errorf("obsolete Cue playback should eventually be removed, stat %s: %v", expired, err)
		}
	}
	for _, path := range sentinels {
		data, err := os.ReadFile(path)
		requireOK(t, err)
		if !bytes.Equal(data, unrelated) {
			t.Errorf("Cue changed the caller's file %s", path)
		}
	}
	original, err := os.ReadFile(path)
	requireOK(t, err)
	if !bytes.Equal(original, source) {
		t.Error("Cue cleanup changed the original recording")
	}
}

func Test_CUE_462_PlaybackStoreIsPrivateAndFallsBack(t *testing.T) {
	cache := listeningCache(t)
	dir := t.TempDir()
	t.Chdir(dir)
	tmp := t.TempDir()
	t.Setenv("TMPDIR", tmp)
	path, _ := recordingWAV(t, dir, "source.wav", 2, 4800, 3100)
	assertPrivate := func(base string, page listeningPage) {
		t.Helper()
		file := playbackPath(t, page.Audio)
		if !filepath.IsLocal(mustRelative(t, base, file)) {
			t.Fatalf("playback %q must be under %q", file, base)
		}
		info, err := os.Stat(file)
		requireOK(t, err)
		if !info.Mode().IsRegular() || info.Mode().Perm()&0o044 != 0 {
			t.Errorf("playback must only be readable by its owner, got %s", info.Mode())
		}
		playbackWAV(t, page.Audio)
	}
	assertPrivate(cache, listenAt(t, "", previewTime, path))
	blockedCache := writeScriptInput(t, dir, "not a cache directory", []byte("leave this file intact"))
	t.Setenv("XDG_CACHE_HOME", blockedCache)
	fallback := listenAt(t, "", previewTime, path)
	assertPrivate(tmp, fallback)
	parent, err := os.Stat(filepath.Dir(playbackPath(t, fallback.Audio)))
	requireOK(t, err)
	if parent.Mode().Perm()&0o077 != 0 || filepath.Dir(playbackPath(t, fallback.Audio)) == tmp {
		t.Errorf("fallback must use a dedicated private temporary directory, got %s with mode %s", fallback.Audio.playbackURL(), parent.Mode())
	}
	t.Setenv("TMPDIR", writeScriptInput(t, dir, "not a temporary directory", []byte("this file must survive too")))
	bad := callScript(t, "", "", previewTime, "", "listen", path)
	diagnostic := scriptFailure(t, bad, "PLAYBACK_STORE_FAILED")
	if !strings.Contains(diagnostic.Hint, "XDG_CACHE_HOME") {
		t.Errorf("store failure must recommend XDG_CACHE_HOME, got %+v", diagnostic)
	}
}

func mustRelative(t *testing.T, base, path string) string {
	t.Helper()
	rel, err := filepath.Rel(base, path)
	requireOK(t, err)
	return rel
}

var listeningRefresh = regexp.MustCompile(`(?i)\b(re-?run|regenerate|recreate|new|repeat|fetch|again)\b`)
