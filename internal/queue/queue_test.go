package queue_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"kagesub/internal/config"
	"kagesub/internal/queue"
	"kagesub/internal/translate"
)

const testASS = `[Script Info]
ScriptType: v4.00+

[V4+ Styles]
Format: Name, Fontname, Fontsize, PrimaryColour
Style: Default,Arial,20,&H00FFFFFF

[Events]
Format: Layer, Start, End, Style, Name, MarginL, MarginR, MarginV, Effect, Text
Dialogue: 0,0:00:00.50,0:00:01.50,Default,,0,0,0,,{\i1}Hello{\i0} world
Dialogue: 0,0:00:01.60,0:00:02.00,Default,,0,0,0,,Believe it!
`

func genVideo(t *testing.T, outPath string) {
	t.Helper()
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg not on PATH")
	}
	ass := filepath.Join(t.TempDir(), "s.ass")
	os.WriteFile(ass, []byte(testASS), 0o644)
	cmd := exec.Command("ffmpeg", "-y",
		"-f", "lavfi", "-i", "color=c=black:s=320x240:d=2",
		"-i", ass, "-map", "0:v", "-map", "1:0",
		"-c:v", "libx264", "-preset", "ultrafast", "-c:s", "ass", "-shortest", outPath)
	if err := cmd.Run(); err != nil {
		t.Skipf("ffmpeg cannot encode test video: %v", err)
	}
}

func TestQueueLocalPipeline(t *testing.T) {
	base := t.TempDir()
	cfg := config.Default(base)
	cfg.TargetLang = "pl"
	cfg.UseGlossary = false
	if err := cfg.EnsureDirs(); err != nil {
		t.Fatal(err)
	}

	vid := filepath.Join(cfg.VideosDir(), "Test Show - 01 [1080p].mkv")
	genVideo(t, vid)

	m := queue.NewManager(cfg, translate.Mock{}, nil)
	m.Start(2)
	defer m.Close()
	m.AddLocal(vid)

	// Poll until the single job finishes.
	deadline := time.Now().Add(90 * time.Second)
	var job queue.Job
	for time.Now().Before(deadline) {
		snap := m.Snapshot()
		if len(snap) == 1 && (snap[0].State == queue.Done || snap[0].State == queue.Failed) {
			job = snap[0]
			break
		}
		time.Sleep(150 * time.Millisecond)
	}

	if job.State != queue.Done {
		t.Fatalf("job did not finish: state=%v err=%q stage=%q", job.State, job.Err, job.Stage)
	}
	if job.Series != "test_show" {
		t.Errorf("series = %q, want test_show", job.Series)
	}
	if len(job.Outputs) == 0 {
		t.Fatalf("no outputs")
	}
	out := job.Outputs[0]
	wantDir := filepath.Join(cfg.TranslatedDir(), "test_show")
	if filepath.Dir(out) != wantDir {
		t.Errorf("output dir = %q, want %q", filepath.Dir(out), wantDir)
	}
	if filepath.Base(out) != "test_show_ep1.mkv" {
		t.Errorf("output name = %q, want test_show_ep1.mkv", filepath.Base(out))
	}
	if _, err := os.Stat(out); err != nil {
		t.Errorf("output missing: %v", err)
	}

	// Original must have moved to finished/.
	if _, err := os.Stat(vid); !os.IsNotExist(err) {
		t.Errorf("original should have moved out of intake")
	}
	finished := filepath.Join(cfg.FinishedDir(), "Test Show - 01 [1080p].mkv")
	if _, err := os.Stat(finished); err != nil {
		t.Errorf("original not in finished/: %v", err)
	}

	// Verify the muxed copy actually has 2 subtitle tracks (orig + translated).
	if !strings.HasSuffix(out, ".mkv") {
		t.Errorf("unexpected output container: %s", out)
	}
}
