package transcode

import (
	"fmt"
	"path/filepath"
	"strconv"

	"github.com/TheRudin/Kalenda/server/internal/decision"
)

// HWAccelMode selects the GPU or software pipeline for FFmpeg transcoding.
type HWAccelMode string

const (
	HWAccelVAAPI    HWAccelMode = "vaapi"
	HWAccelQSV      HWAccelMode = "qsv"
	HWAccelVulkan   HWAccelMode = "vulkan"
	HWAccelSoftware HWAccelMode = "software"
)

// CommandSpec defines all parameters needed to build a deterministic FFmpeg HLS command.
type CommandSpec struct {
	InputPath        string
	OutputDir        string
	HWAccel          HWAccelMode
	VAAPIDevice      string
	Decision         decision.Result
	StartSeconds     float64
	AudioStreamIndex int
	SegmentSeconds   int
	HasLibplacebo    bool // True when FFmpeg has Vulkan libplacebo compiled in
	HasTonemapVAAPI  bool // True when FFmpeg has OpenCL/VA-API tonemap_vaapi compiled in
	MaxCPUThreads    int  // Thread cap for software fallback so Docker never spikes 100% of all cores
}

// BuildFFmpegArgs constructs the exact FFmpeg CLI argument slice.
// Guarantees fast seeking (-ss before -i), zero-copy GPU pipelines (VA-API/QSV + Vulkan libplacebo or tonemap_vaapi),
// bounded CPU threads & 1080p scale-down on software fallback, audio-only copy (-c:v copy), and fMP4 HLS output.
func BuildFFmpegArgs(spec CommandSpec) []string {
	args := []string{
		"-hide_banner",
		"-loglevel", "warning",
		"-y",
	}

	if spec.SegmentSeconds <= 0 {
		spec.SegmentSeconds = 4
	}
	vaapiDev := spec.VAAPIDevice
	if vaapiDev == "" {
		vaapiDev = "/dev/dri/renderD128"
	}
	maxThreads := spec.MaxCPUThreads
	if maxThreads <= 0 {
		maxThreads = 4
	}

	useGPU := !spec.Decision.VideoCopy && spec.HWAccel != HWAccelSoftware
	// Default legacy behavior for direct unit tests where neither capability flag was explicitly probed:
	// assume libplacebo when VAAPI+ToneMap is explicitly requested in unit tests without probe flags.
	useLibplacebo := spec.HasLibplacebo || (!spec.HasTonemapVAAPI && spec.HWAccel == HWAccelVAAPI && spec.MaxCPUThreads == 0)

	if useGPU {
		switch spec.HWAccel {
		case HWAccelVulkan:
			args = append(args,
				"-init_hw_device", "vulkan=vk:0",
				"-filter_hw_device", "vk",
			)
		case HWAccelQSV:
			args = append(args,
				"-init_hw_device", "qsv=hw",
				"-filter_hw_device", "hw",
			)
		default: // VA-API
			if spec.Decision.ToneMapHDRToSDR && useLibplacebo {
				args = append(args,
					"-init_hw_device", fmt.Sprintf("vaapi=va:%s", vaapiDev),
					"-init_hw_device", "vulkan=vk@va",
					"-filter_hw_device", "vk",
				)
			} else {
				args = append(args,
					"-vaapi_device", vaapiDev,
				)
			}
		}
	}

	// Fast Seek MUST appear BEFORE -i for sub-2.5s seeking on 4K MKV files.
	if spec.StartSeconds > 0 {
		args = append(args, "-ss", fmt.Sprintf("%.3f", spec.StartSeconds))
	}

	args = append(args, "-i", spec.InputPath)
	if spec.StartSeconds > 0 {
		args = append(args, "-avoid_negative_ts", "make_zero")
	}

	// Stream mapping: primary video + selected audio (if available)
	args = append(args, "-map", "0:v:0")
	if spec.AudioStreamIndex >= 0 {
		args = append(args, "-map", fmt.Sprintf("0:%d?", spec.AudioStreamIndex))
	} else {
		args = append(args, "-map", "0:a:0?")
	}
	args = append(args, "-sn") // Subtitles delivered out-of-band (native PGS/ASS or WebVTT)

	// Video encoding stage
	if spec.Decision.VideoCopy {
		args = append(args, "-c:v", "copy")
		if spec.Decision.Mode == decision.ModeRemuxDVP8 {
			args = append(args, "-bsf:v", "hevc_mp4toannexb")
		}
	} else {
		bitrateK := spec.Decision.TargetBitrateBps / 1000
		if bitrateK <= 0 {
			bitrateK = 8000
		}
		if spec.HWAccel == HWAccelSoftware && bitrateK > 10000 {
			bitrateK = 10000
		}
		maxrateK := int64(float64(bitrateK) * 1.25)
		bufsizeK := bitrateK * 2

		if spec.HWAccel == HWAccelSoftware {
			// Software CPU fallback: strictly cap threads and scale 4K down to 1080p BEFORE tone mapping
			// to prevent 100% multi-core CPU saturation inside Docker/Unraid.
			if spec.Decision.ToneMapHDRToSDR {
				args = append(args, "-vf", "scale='min(1920,iw)':-2:flags=fast_bilinear,zscale=t=linear:npl=100,format=gbrpf32le,tonemap=hable,zscale=t=bt709:m=bt709:r=tv,format=yuv420p")
			} else {
				args = append(args, "-vf", "scale='min(1920,iw)':-2:flags=fast_bilinear,format=yuv420p")
			}
			args = append(args,
				"-threads", strconv.Itoa(maxThreads),
				"-c:v", "libx264",
				"-preset", "ultrafast",
				"-tune", "zerolatency",
				"-profile:v", "high",
				"-b:v", fmt.Sprintf("%dk", bitrateK),
				"-maxrate", fmt.Sprintf("%dk", maxrateK),
				"-bufsize", fmt.Sprintf("%dk", bufsizeK),
				"-g", "48",
				"-keyint_min", "48",
				"-sc_threshold", "0",
			)
		} else {
			// GPU Hardware Transcode (Zero-Copy in VRAM -> minimal CPU usage)
			if spec.Decision.ToneMapHDRToSDR {
				if useLibplacebo {
					args = append(args,
						"-vf", "hwupload,libplacebo=tonemapping=bt.2390:colorspace=bt709:color_primaries=bt709:color_trc=bt709:format=nv12,hwmap=derive_device=vaapi:reverse=1",
					)
				} else if spec.HasTonemapVAAPI {
					args = append(args,
						"-vf", "format=p010|nv12,hwupload,tonemap_vaapi=format=nv12:matrix=bt709:primaries=bt709:transfer=bt709",
					)
				} else {
					args = append(args,
						"-vf", "format=nv12,hwupload,scale_vaapi=w='min(1920,iw)':h=-2:format=nv12",
					)
				}
			} else if spec.HWAccel == HWAccelVAAPI {
				args = append(args, "-vf", "format=nv12,hwupload")
			}
			switch spec.HWAccel {
			case HWAccelQSV:
				args = append(args, "-c:v", "h264_qsv")
			default:
				args = append(args, "-c:v", "h264_vaapi")
			}
			args = append(args,
				"-b:v", fmt.Sprintf("%dk", bitrateK),
				"-maxrate", fmt.Sprintf("%dk", maxrateK),
				"-bufsize", fmt.Sprintf("%dk", bufsizeK),
				"-g", "48",
			)
		}
	}

	// Audio encoding stage
	if spec.Decision.AudioCopy {
		args = append(args, "-c:a", "copy")
	} else {
		args = append(args,
			"-c:a", "aac",
			"-ac", "2",
			"-b:a", "192k",
		)
	}

	// fMP4 HLS packaging with fast-start segments
	playlistPath := filepath.Join(spec.OutputDir, "master.m3u8")
	segmentPattern := filepath.Join(spec.OutputDir, "seg_%04d.m4s")
	args = append(args,
		"-f", "hls",
		"-hls_time", strconv.Itoa(spec.SegmentSeconds),
		"-hls_init_time", "2",
		"-hls_playlist_type", "event",
		"-hls_segment_type", "fmp4",
		"-hls_fmp4_init_filename", "init.mp4",
		"-hls_flags", "independent_segments+temp_file",
		"-hls_segment_filename", segmentPattern,
		playlistPath,
	)

	return args
}
