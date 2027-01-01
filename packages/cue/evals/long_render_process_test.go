package evals_test

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

type deliveryProgressLine struct {
	at   time.Time
	text string
}

type deliveryProgressLog struct {
	partial string
	lines   []deliveryProgressLine
}

func (l *deliveryProgressLog) Write(p []byte) (int, error) {
	l.partial += string(p)
	for {
		line, rest, complete := strings.Cut(l.partial, "\n")
		if !complete {
			return len(p), nil
		}
		l.lines = append(l.lines, deliveryProgressLine{time.Now(), line})
		l.partial = rest
	}
}

var progressPercent = regexp.MustCompile(`(?:^|[^.0-9])([0-9]+(?:\.[0-9]+)?)\s*%`)
var progressPart = regexp.MustCompile(`[[:alpha:]]`)

func deliveryProgressShare(line string) (float64, bool) {
	match := progressPercent.FindStringSubmatchIndex(line)
	if match == nil || !progressPart.MatchString(line[:match[2]]+line[match[1]:]) {
		return 0, false
	}
	percent, err := strconv.ParseFloat(line[match[2]:match[3]], 64)
	return percent, err == nil && percent >= 0 && percent <= 100
}

type longDeliveryResult struct {
	result   commandResult
	progress []deliveryProgressLine
	started  time.Time
	ended    time.Time
	peakRSS  int64
}

type longDeliveryProcess struct {
	*scriptProcess
	progress deliveryProgressLog
	started  time.Time
	finished chan struct{}
	waitErr  error
}

func newLongDelivery(t *testing.T, root string, args ...string) *longDeliveryProcess {
	t.Helper()
	p := &longDeliveryProcess{scriptProcess: newScriptProcess(t, root, previewTime, args...)}
	p.command.Env = append(p.command.Environ(), "CUE_EVAL_AUDIO_STATS=1", "TMPDIR="+t.TempDir())
	p.command.Stderr = io.MultiWriter(&p.stderr, &p.progress)
	return p
}

func (p *longDeliveryProcess) start(t *testing.T) {
	t.Helper()
	p.started = time.Now()
	requireOK(t, p.command.Start())
	p.finished = make(chan struct{})
	go func() {
		p.waitErr = p.command.Wait()
		close(p.finished)
	}()
	t.Cleanup(func() {
		select {
		case <-p.finished:
		default:
			p.command.Process.Kill()
			<-p.finished
		}
	})
}

func (p *longDeliveryProcess) wait(t *testing.T) longDeliveryResult {
	t.Helper()
	<-p.finished
	ended := time.Now()
	state := p.command.ProcessState
	if state == nil {
		t.Fatalf("delivery process did not exit normally: %v", p.waitErr)
	}
	return longDeliveryResult{
		result:   decodeCommand(t, state.ExitCode(), p.stdout.Bytes(), p.stderr.Bytes()),
		progress: p.progress.lines,
		started:  p.started,
		ended:    ended,
		peakRSS:  deliveryPeakRSS(state),
	}
}

func runLongDelivery(t *testing.T, root string, args ...string) longDeliveryResult {
	t.Helper()
	p := newLongDelivery(t, root, args...)
	p.start(t)
	return p.wait(t)
}

func assertDeliveryProgress(t *testing.T, run longDeliveryResult) {
	t.Helper()
	last := run.started
	var previous float64
	for _, event := range run.progress {
		share, valid := deliveryProgressShare(event.text)
		if !valid {
			t.Errorf("stderr progress must name the part and share done, got %q", event.text)
			continue
		}
		if gap := event.at.Sub(last); gap > 5*time.Second+250*time.Millisecond {
			t.Errorf("stderr progress was quiet for %s during delivery", gap)
		}
		if share < previous {
			t.Errorf("the share done went backwards from %.1f%% to %.1f%%", previous, share)
		}
		previous = share
		last = event.at
	}
	if len(run.progress) == 0 {
		t.Error("delivery wrote no progress to stderr")
	}
	if gap := run.ended.Sub(last); gap > 5*time.Second+250*time.Millisecond {
		t.Errorf("stderr progress was quiet for %s before the final result", gap)
	}
}

func Test_CUE_557_CheckAndRenderStreamProgressToStderr(t *testing.T) {
	root := recordedProgram(t, 3)
	for _, verb := range []string{"check", "render"} {
		t.Run(verb, func(t *testing.T) {
			run := runLongDelivery(t, root, verb, "program")
			readDeliverySummary(t, run.result)
			assertDeliveryProgress(t, run)
		})
	}
}

type deliveryCheckpoint struct {
	lock         sync.Mutex
	root, marker string
	before       map[string]bool
	progress     deliveryProgressLog
	completed    map[int]bool
}

func newDeliveryCheckpoint(root, marker string) (*deliveryCheckpoint, error) {
	before, err := readDeliveryProjectFiles(root)
	return &deliveryCheckpoint{root: root, marker: marker, before: before, completed: make(map[int]bool)}, err
}

var checkpointPart = regexp.MustCompile(`(?i)\b(scene|chapter|part)[ :#-]+([0-9]+)\b`)

// A named part together with newly retained bytes establishes a publish
// boundary. The test never needs to interpret the cache files themselves.
func (p *deliveryCheckpoint) completedChapter(line string, files map[string]bool) {
	match := checkpointPart.FindStringSubmatch(line)
	if match == nil {
		return
	}
	id, _ := strconv.Atoi(match[2])
	if strings.EqualFold(match[1], "part") || (strings.EqualFold(match[1], "chapter") && id < 7) {
		id += 6
	}
	if id < 7 || id >= 7+len(interruptionChapterMS) {
		return
	}
	for path := range files {
		name := filepath.Base(path)
		if p.before[path] || strings.HasPrefix(name, ".") || strings.HasPrefix(name, "stage-") ||
			strings.HasSuffix(name, "-journal") || strings.HasSuffix(name, "-shm") || strings.HasSuffix(name, "-wal") {
			continue
		}
		info, err := os.Stat(path)
		if err == nil && info.Size() > 0 {
			p.completed[id] = true
			p.before = files
			return
		}
	}
}

func (p *deliveryCheckpoint) Write(data []byte) (int, error) {
	p.lock.Lock()
	defer p.lock.Unlock()
	n, err := os.Stderr.Write(data)
	previousLines := len(p.progress.lines)
	p.progress.Write(data)
	for _, line := range p.progress.lines[previousLines:] {
		share, valid := deliveryProgressShare(line.text)
		if !valid || share <= 0 || share >= 100 {
			continue
		}
		files, err := readDeliveryProjectFiles(p.root)
		if err != nil {
			return n, err
		}
		p.completedChapter(line.text, files)
		if len(p.completed) < 2 || len(p.completed) == len(interruptionChapterMS) {
			continue
		}
		body, err := json.Marshal(p.completed)
		if err != nil {
			return n, err
		}
		if err := os.WriteFile(p.marker, body, 0o600); err != nil {
			return n, err
		}
		// The child stays inside the actual delivery command while the
		// parent terminates it with multiple published parts on disk.
		for {
			time.Sleep(time.Second)
		}
	}
	return n, err
}

var interruptionChapterMS = [...]int{410, 460, 510, 570, 640}

func Test_CUE_558_InterruptedDeliveryResumesAndConcurrentRunsAgree(t *testing.T) {
	for _, verb := range []string{"check", "render"} {
		t.Run(verb, func(t *testing.T) {
			root := programFixture(t, len(interruptionChapterMS))
			var chapters []deliveryWorkRange
			for i, ms := range interruptionChapterMS {
				id := fmt.Sprintf("%02d", i+7)
				programRecording(t, root, id, ms, stereoTone(890, 1000+i*450, 700+i*350))
				start := 0
				if i > 0 {
					start = chapters[i-1].EndFrame
				}
				chapters = append(chapters, deliveryWorkRange{Scene: "scene:" + id, StartFrame: start, EndFrame: start + ms*48})
			}
			checkpoint := filepath.Join(t.TempDir(), "completed-parts")
			interrupted := newLongDelivery(t, root, verb, "program")
			interrupted.command.Env = append(interrupted.command.Env, "CUE_EVAL_PROGRESS_CHECKPOINT="+checkpoint)
			interrupted.start(t)
			deadline := time.After(20 * time.Second)
			tick := time.NewTicker(2 * time.Millisecond)
			defer tick.Stop()
		waiting:
			for {
				select {
				case <-tick.C:
					if body, err := os.ReadFile(checkpoint); err == nil && json.Valid(body) {
						break waiting
					}
				case <-interrupted.finished:
					t.Fatalf("delivery ended before reporting multiple published parts to interrupt: %v (%s)", interrupted.waitErr, interrupted.stderr.String())
				case <-deadline:
					t.Fatal("delivery never reported multiple finished parts to interrupt")
				}
			}
			requireOK(t, interrupted.command.Process.Kill())
			<-interrupted.finished
			if interrupted.waitErr == nil {
				t.Fatal("interrupted delivery completed successfully")
			}
			body, err := os.ReadFile(checkpoint)
			requireOK(t, err)
			var completed map[int]bool
			requireOK(t, json.Unmarshal(body, &completed))
			if len(completed) < 2 || len(completed) == len(chapters) {
				t.Fatalf("interruption must retain multiple but not all chapters, got %v", completed)
			}

			readGate, writeGate, err := os.Pipe()
			requireOK(t, err)
			defer readGate.Close()
			defer writeGate.Close()
			first := newLongDelivery(t, root, verb, "program")
			second := newLongDelivery(t, root, verb, "program")
			for _, p := range []*longDeliveryProcess{first, second} {
				p.command.Stdin = readGate
				p.start(t)
			}
			requireOK(t, writeGate.Close())
			one, two := first.wait(t).result, second.wait(t).result
			want := readDeliverySummary(t, one)
			if want.Frames != chapters[len(chapters)-1].EndFrame {
				t.Fatalf("resumed delivery produced only part of the requested program: %+v", want)
			}
			if got := readDeliverySummary(t, two); !reflect.DeepEqual(got, want) || one.projectIdentity != two.projectIdentity {
				t.Errorf("concurrent deliveries disagreed: %+v and %+v", want, got)
			}
			for _, resumed := range []commandResult{one, two} {
				assertInterruptedDeliveryReuse(t, resumed, chapters, completed)
			}
			if verb == "render" {
				for _, result := range []commandResult{one, two} {
					ref := programRenderRef(t, result)
					page := listenAt(t, root, previewTime, ref, "--stereo")
					file, err := os.ReadFile(playbackPath(t, page.Audio))
					requireOK(t, err)
					if bytesDigest(file) != want.Digest {
						t.Error("concurrent render exposed an incomplete saved artifact")
					}
				}
			}
		})
	}
}

func assertInterruptedDeliveryReuse(t *testing.T, resumed commandResult, chapters []deliveryWorkRange, completed map[int]bool) {
	t.Helper()
	stats := readDeliveryCacheWork(t, resumed)
	reused := interruptionProgramRanges(t, stats.Reused, chapters)
	recomputed := interruptionProgramRanges(t, stats.Recomputed, chapters)
	for id := range completed {
		part := chapters[id-7]
		cursor := part.StartFrame
		for _, span := range reused {
			if span.StartFrame <= cursor && span.EndFrame > cursor {
				cursor = span.EndFrame
			}
		}
		if cursor < part.EndFrame {
			t.Errorf("resumed delivery must reuse every frame of %s [%d,%d), got reused ranges %+v",
				part.Scene, part.StartFrame, part.EndFrame, reused)
		}
		for _, span := range recomputed {
			if span.StartFrame < part.EndFrame && span.EndFrame > part.StartFrame {
				t.Errorf("resumed delivery recomputed finished %s [%d,%d): %+v", part.Scene, part.StartFrame, part.EndFrame, span)
			}
		}
	}
	// At 48 kHz and with no edit, layers or overlaps, an uncached chapter
	// decodes one original frame per recomputed frame. A concurrent run may
	// publish remaining work first, so use this invocation's actual ranges.
	var expectedDecode int64
	previousEnd := 0
	for _, span := range recomputed {
		expectedDecode += int64(max(0, span.EndFrame-max(previousEnd, span.StartFrame)))
		previousEnd = max(previousEnd, span.EndFrame)
	}
	if *stats.SourceFrames != expectedDecode {
		t.Errorf("resumed delivery decoded %d original frames, want %d from its unfinished ranges %+v",
			*stats.SourceFrames, expectedDecode, recomputed)
	}
}

func interruptionProgramRanges(t *testing.T, work, chapters []deliveryWorkRange) []deliveryWorkRange {
	t.Helper()
	ranges := slices.Clone(work)
	for i, span := range ranges {
		limit := chapters[len(chapters)-1].EndFrame
		if span.Scene != "" {
			scene := "scene:" + strings.TrimPrefix(span.Scene, "scene:")
			chapter := slices.IndexFunc(chapters, func(chapter deliveryWorkRange) bool { return chapter.Scene == scene })
			if chapter < 0 {
				t.Fatalf("delivery reported a range for an unknown chapter: %+v", span)
			}
			part := chapters[chapter]
			limit = part.EndFrame - part.StartFrame
			ranges[i].StartFrame += part.StartFrame
			ranges[i].EndFrame += part.StartFrame
		}
		if span.StartFrame < 0 || span.StartFrame >= span.EndFrame || span.EndFrame > limit {
			t.Fatalf("delivery reported an invalid range: %+v", span)
		}
	}
	slices.SortFunc(ranges, func(a, b deliveryWorkRange) int { return a.StartFrame - b.StartFrame })
	return ranges
}

func deliveryResultRevision(t *testing.T, result commandResult) string {
	t.Helper()
	got := successJSON[struct {
		Program struct {
			InputRevision string `json:"input_revision"`
		}
	}](t, result)
	return got.Program.InputRevision
}

func validateDeliveryScratch(t *testing.T, dir string) {
	t.Helper()
	entries, err := os.ReadDir(dir)
	requireOK(t, err)
	for _, entry := range entries {
		info, err := entry.Info()
		requireOK(t, err)
		if info.Mode().Perm()&0o077 != 0 {
			t.Errorf("temporary project data %s must stay private, mode %s", entry.Name(), info.Mode())
		}
	}
}
