package transcode

import (
	"slices"
	"strings"
	"testing"

	"github.com/TheRudin/Kalenda/server/internal/decision"
)

func TestBuildFFmpegArgsVAAPIVulkanLibplaceboFastSeek(t *testing.T) {
	args := BuildFFmpegArgs(CommandSpec{
		InputPath:    "/media/movie.mkv",
		OutputDir:    "/dev/shm/kalenda/sess-1",
		HWAccel:      HWAccelVAAPI,
		VAAPIDevice:  "/dev/dri/renderD128",
		StartSeconds: 123.5,
		Decision: decision.Result{
			Mode:             decision.ModeTranscodeVideoTonemap,
			VideoCopy:        false,
			AudioCopy:        false,
			ToneMapHDRToSDR:  true,
			TargetBitrateBps: 14_000_000,
		},
		AudioStreamIndex: 1,
		SegmentSeconds:   4,
	})

	joined := strings.Join(args, " ")

	// Fast seek: -ss MUST come strictly before -i
	ssIdx := slices.Index(args, "-ss")
	iIdx := slices.Index(args, "-i")
	if ssIdx == -1 || iIdx == -1 || ssIdx >= iIdx {
		t.Fatalf("expected -ss before -i for fast seeking, got args: %s", joined)
	}

	// VA-API + Vulkan libplacebo tone mapping
	if !strings.Contains(joined, "vaapi=va:/dev/dri/renderD128") || !strings.Contains(joined, "vulkan=vk@va") {
		t.Fatalf("expected VA-API + Vulkan hw device initialization, got: %s", joined)
	}
	if !strings.Contains(joined, "libplacebo=tonemapping=bt.2390") {
		t.Fatalf("expected Vulkan libplacebo HDR->SDR tone mapping filter, got: %s", joined)
	}
	if !strings.Contains(joined, "-c:v h264_vaapi") {
		t.Fatalf("expected h264_vaapi encoder, got: %s", joined)
	}

	// fMP4 HLS packaging
	for _, flag := range []string{"-f hls", "-hls_segment_type fmp4", "-hls_fmp4_init_filename init.mp4", "-hls_init_time 2", "seg_%04d.m4s"} {
		if !strings.Contains(joined, flag) {
			t.Fatalf("missing required fMP4 HLS flag %q in %s", flag, joined)
		}
	}
}

func TestBuildFFmpegArgsAudioOnlyCopy(t *testing.T) {
	args := BuildFFmpegArgs(CommandSpec{
		InputPath: "/media/movie.mkv",
		OutputDir: "/dev/shm/kalenda/sess-2",
		HWAccel:   HWAccelVAAPI,
		Decision: decision.Result{
			Mode:      decision.ModeAudioOnlyTranscode,
			VideoCopy: true,
			AudioCopy: false,
		},
		AudioStreamIndex: 1,
	})

	joined := strings.Join(args, " ")
	if !strings.Contains(joined, "-c:v copy") {
		t.Fatalf("expected -c:v copy for audio-only transcode, got: %s", joined)
	}
	if !strings.Contains(joined, "-c:a aac") {
		t.Fatalf("expected -c:a aac audio transcode, got: %s", joined)
	}
}
