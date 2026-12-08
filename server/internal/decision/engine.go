package decision

import (
	"slices"
	"strings"
)

// PlaybackMode encodes the deterministic 4-stage decision cascade.
type PlaybackMode string

const (
	ModeDirectPlay            PlaybackMode = "DIRECT_PLAY"
	ModeRemux                 PlaybackMode = "REMUX"
	ModeRemuxDVP8             PlaybackMode = "REMUX_P8"
	ModeFallbackHDR10         PlaybackMode = "FALLBACK_HDR10"
	ModeAudioOnlyTranscode    PlaybackMode = "AUDIO_ONLY_TRANSCODE"
	ModeTranscodeVideoTonemap PlaybackMode = "TRANSCODE_VIDEO_TONEMAP"
	ModeTranscodeBitrateCap   PlaybackMode = "TRANSCODE_BITRATE_CAP"
)

// StreamInfo describes an individual track of a media item.
type StreamInfo struct {
	ID           string `json:"id"`
	StreamIndex  int    `json:"stream_index"`
	StreamType   string `json:"stream_type"` // video | audio | subtitle
	Codec        string `json:"codec"`
	Language     string `json:"language"`
	BitDepth     int    `json:"bit_depth"`
	HDRFormat    string `json:"hdr_format"` // SDR | HDR10 | HDR10+ | DV_P7 | DV_P8
	Channels     int    `json:"channels"`
	IsForced     bool   `json:"is_forced"`
	IsDefault    bool   `json:"is_default"`
	ExternalPath string `json:"external_path,omitempty"`
}

// MediaProfile describes the source file properties evaluated by the Decision Engine.
type MediaProfile struct {
	Container  string       `json:"container"` // mkv | mp4 | webm
	BitrateBps int64        `json:"bitrate_bps"`
	Width      int          `json:"width"`
	Height     int          `json:"height"`
	Streams    []StreamInfo `json:"streams"`
}

// ClientCapabilities declares what codecs, HDR formats, containers, and bandwidth the client supports.
type ClientCapabilities struct {
	Platform            string   `json:"platform"`              // android_tv | android_mobile | web
	SupportedContainers []string `json:"supported_containers"`  // e.g. ["mkv","mp4"] or ["fmp4","mp4"]
	SupportedVideo      []string `json:"supported_video"`       // e.g. ["hevc","h264","av1"]
	SupportedAudio      []string `json:"supported_audio"`       // e.g. ["truehd","dts","eac3","ac3","aac","opus"]
	SupportedHDR        []string `json:"supported_hdr"`         // e.g. ["SDR","HDR10","HDR10+","DV_P8"]
	Supports10Bit       bool     `json:"supports_10bit"`
	MaxBitrateBps       int64    `json:"max_bitrate_bps"`       // 0 = unlimited (LAN Direct Play)
	SupportsDVP7ToP8    bool     `json:"supports_dv_p7_to_p8"`  // Whether client prefers RPU P8 remux vs HDR10 base fallback
}

// ProfilePreferences specifies user profile language & forced-subtitle rules.
type ProfilePreferences struct {
	PrefAudioLang   string `json:"pref_audio_lang"`
	PrefSubLang     string `json:"pref_sub_lang"`
	ForceSubEnabled bool   `json:"force_sub_enabled"`
}

// Result is the deterministic output of the Decision Engine.
type Result struct {
	Mode              PlaybackMode `json:"mode"`
	Stage             int          `json:"stage"` // 1=DirectPlay, 2=Remux, 3=AudioOnlyTranscode, 4=FullGPUTranscode
	Reason            string       `json:"reason"`
	VideoCopy         bool         `json:"video_copy"`
	AudioCopy         bool         `json:"audio_copy"`
	ToneMapHDRToSDR   bool         `json:"tone_map_hdr_to_sdr"`
	TargetVideoCodec  string       `json:"target_video_codec"`
	TargetAudioCodec  string       `json:"target_audio_codec"`
	TargetBitrateBps  int64        `json:"target_bitrate_bps"`
	SelectedAudio     *StreamInfo  `json:"selected_audio,omitempty"`
	SelectedSubtitle  *StreamInfo  `json:"selected_subtitle,omitempty"`
}

// TrackSelection holds auto-selected audio and subtitle streams.
type TrackSelection struct {
	Audio    *StreamInfo `json:"audio,omitempty"`
	Subtitle *StreamInfo `json:"subtitle,omitempty"`
}

// Evaluate applies Kalenda's strict deterministic 4-stage playback cascade:
// Stage 1: Direct Play -> Stage 2: Remux (fMP4 / DV P7 fallback) -> Stage 3: Audio-Only Transcode -> Stage 4: Full GPU Transcode.
func Evaluate(media MediaProfile, caps ClientCapabilities, prefs ProfilePreferences) Result {
	tracks := SelectTracks(media.Streams, prefs)

	var video *StreamInfo
	for i := range media.Streams {
		if media.Streams[i].StreamType == "video" {
			video = &media.Streams[i]
			break
		}
	}

	audio := tracks.Audio
	if video == nil {
		return Result{
			Mode:             ModeDirectPlay,
			Stage:            1,
			Reason:           "no video stream detected; direct file delivery",
			VideoCopy:        true,
			AudioCopy:        true,
			SelectedAudio:    audio,
			SelectedSubtitle: tracks.Subtitle,
		}
	}

	videoCodec := normalizeCodec(video.Codec)
	hdrFormat := normalizeHDR(video.HDRFormat)
	container := normalizeContainer(media.Container)

	// Stage 4 Check A: Bandwidth cap exceeded (e.g. mobile 10 Mbit/s cap on 60 Mbit/s 4K remux)
	if caps.MaxBitrateBps > 0 && media.BitrateBps > caps.MaxBitrateBps {
		needsToneMap := hdrFormat != "SDR" && !supportsHDR(caps, hdrFormat)
		return Result{
			Mode:             ModeTranscodeBitrateCap,
			Stage:            4,
			Reason:           "source bitrate exceeds client max_bitrate_bps cap",
			VideoCopy:        false,
			AudioCopy:        false,
			ToneMapHDRToSDR:  needsToneMap,
			TargetVideoCodec: preferredTargetVideo(caps),
			TargetAudioCodec: preferredTargetAudio(caps),
			TargetBitrateBps: caps.MaxBitrateBps,
			SelectedAudio:    audio,
			SelectedSubtitle: tracks.Subtitle,
		}
	}

	videoCodecSupported := containsFold(caps.SupportedVideo, videoCodec)
	bitDepthSupported := video.BitDepth <= 8 || caps.Supports10Bit

	// Stage 4 Check B: Video codec or 10-bit unsupported
	if !videoCodecSupported || !bitDepthSupported {
		return Result{
			Mode:             ModeTranscodeVideoTonemap,
			Stage:            4,
			Reason:           "client does not support source video codec or 10-bit depth",
			VideoCopy:        false,
			AudioCopy:        false,
			ToneMapHDRToSDR:  hdrFormat != "SDR",
			TargetVideoCodec: preferredTargetVideo(caps),
			TargetAudioCodec: preferredTargetAudio(caps),
			TargetBitrateBps: targetBitrate(media.BitrateBps, caps.MaxBitrateBps),
			SelectedAudio:    audio,
			SelectedSubtitle: tracks.Subtitle,
		}
	}

	// Special DV Profile 7 handling (e.g., Homatics Box R 4K Plus / Android TV supporting DV_P8 or HDR10 base layer)
	if hdrFormat == "DV_P7" && !supportsHDR(caps, "DV_P7") {
		if supportsHDR(caps, "DV_P8") && caps.SupportsDVP7ToP8 {
			audioOK := audio == nil || containsFold(caps.SupportedAudio, normalizeCodec(audio.Codec))
			return Result{
				Mode:             ModeRemuxDVP8,
				Stage:            2,
				Reason:           "Dolby Vision Profile 7 remuxed to Profile 8.1 RPU for client compatibility",
				VideoCopy:        true,
				AudioCopy:        audioOK,
				ToneMapHDRToSDR:  false,
				TargetVideoCodec: videoCodec,
				TargetAudioCodec: targetAudioOrCopy(audio, audioOK, caps),
				TargetBitrateBps: media.BitrateBps,
				SelectedAudio:    audio,
				SelectedSubtitle: tracks.Subtitle,
			}
		}
		if supportsHDR(caps, "HDR10") || supportsHDR(caps, "DV_P8") {
			audioOK := audio == nil || containsFold(caps.SupportedAudio, normalizeCodec(audio.Codec))
			return Result{
				Mode:             ModeFallbackHDR10,
				Stage:            2,
				Reason:           "Dolby Vision Profile 7 falling back to HDR10 base layer",
				VideoCopy:        true,
				AudioCopy:        audioOK,
				ToneMapHDRToSDR:  false,
				TargetVideoCodec: videoCodec,
				TargetAudioCodec: targetAudioOrCopy(audio, audioOK, caps),
				TargetBitrateBps: media.BitrateBps,
				SelectedAudio:    audio,
				SelectedSubtitle: tracks.Subtitle,
			}
		}
	}

	// Stage 4 Check C: Source is HDR and client only supports SDR -> GPU HDR->SDR tone mapping required
	if hdrFormat != "SDR" && !supportsHDR(caps, hdrFormat) {
		return Result{
			Mode:             ModeTranscodeVideoTonemap,
			Stage:            4,
			Reason:           "client does not support source HDR format; applying Vulkan libplacebo HDR-to-SDR tone mapping",
			VideoCopy:        false,
			AudioCopy:        false,
			ToneMapHDRToSDR:  true,
			TargetVideoCodec: preferredTargetVideo(caps),
			TargetAudioCodec: preferredTargetAudio(caps),
			TargetBitrateBps: targetBitrate(media.BitrateBps, caps.MaxBitrateBps),
			SelectedAudio:    audio,
			SelectedSubtitle: tracks.Subtitle,
		}
	}

	// Stage 3 Check: Video is compatible, check audio codec
	audioSupported := audio == nil || containsFold(caps.SupportedAudio, normalizeCodec(audio.Codec))
	if !audioSupported {
		return Result{
			Mode:             ModeAudioOnlyTranscode,
			Stage:            3,
			Reason:           "video stream copied (-c:v copy); audio stream transcoded for client compatibility",
			VideoCopy:        true,
			AudioCopy:        false,
			ToneMapHDRToSDR:  false,
			TargetVideoCodec: videoCodec,
			TargetAudioCodec: preferredTargetAudio(caps),
			TargetBitrateBps: media.BitrateBps,
			SelectedAudio:    audio,
			SelectedSubtitle: tracks.Subtitle,
		}
	}

	// Stage 2 Check: Video + Audio compatible, check container (e.g. MKV -> fMP4 remux for web/Apple)
	containerSupported := len(caps.SupportedContainers) == 0 || containsFold(caps.SupportedContainers, container)
	if !containerSupported {
		return Result{
			Mode:             ModeRemux,
			Stage:            2,
			Reason:           "remuxing compatible streams into fMP4 container without re-encoding",
			VideoCopy:        true,
			AudioCopy:        true,
			ToneMapHDRToSDR:  false,
			TargetVideoCodec: videoCodec,
			TargetAudioCodec: targetAudioOrCopy(audio, true, caps),
			TargetBitrateBps: media.BitrateBps,
			SelectedAudio:    audio,
			SelectedSubtitle: tracks.Subtitle,
		}
	}

	// Stage 1: Direct Play Zero-Copy Fast-Path
	return Result{
		Mode:             ModeDirectPlay,
		Stage:            1,
		Reason:           "full client compatibility; serving via zero-copy HTTP 206 Direct Play",
		VideoCopy:        true,
		AudioCopy:        true,
		ToneMapHDRToSDR:  false,
		TargetVideoCodec: videoCodec,
		TargetAudioCodec: targetAudioOrCopy(audio, true, caps),
		TargetBitrateBps: media.BitrateBps,
		SelectedAudio:    audio,
		SelectedSubtitle: tracks.Subtitle,
	}
}

// SelectTracks implements Kalenda's Auto-Language & Forced-Sub engine.
func SelectTracks(streams []StreamInfo, prefs ProfilePreferences) TrackSelection {
	prefAudio := normalizeLang(prefs.PrefAudioLang)
	prefSub := normalizeLang(prefs.PrefSubLang)

	var audioStreams []StreamInfo
	var subStreams []StreamInfo
	for _, s := range streams {
		switch s.StreamType {
		case "audio":
			audioStreams = append(audioStreams, s)
		case "subtitle":
			subStreams = append(subStreams, s)
		}
	}

	var chosenAudio *StreamInfo
	// 1. Prefer highest-channel audio matching profile's preferred language
	for i := range audioStreams {
		if prefAudio != "" && normalizeLang(audioStreams[i].Language) == prefAudio {
			if chosenAudio == nil || audioStreams[i].Channels > chosenAudio.Channels {
				s := audioStreams[i]
				chosenAudio = &s
			}
		}
	}
	// 2. Fall back to default audio stream
	if chosenAudio == nil {
		for i := range audioStreams {
			if audioStreams[i].IsDefault {
				s := audioStreams[i]
				chosenAudio = &s
				break
			}
		}
	}
	// 3. Fall back to first audio stream
	if chosenAudio == nil && len(audioStreams) > 0 {
		s := audioStreams[0]
		chosenAudio = &s
	}

	var chosenSub *StreamInfo
	chosenAudioLang := ""
	if chosenAudio != nil {
		chosenAudioLang = normalizeLang(chosenAudio.Language)
	}

	// Forced subtitle priority: when audio matches preferred language and force_sub_enabled is true,
	// automatically activate a forced subtitle in the preferred subtitle/audio language.
	if prefs.ForceSubEnabled {
		targetForcedLang := prefSub
		if targetForcedLang == "" {
			targetForcedLang = prefAudio
		}
		for i := range subStreams {
			if subStreams[i].IsForced && (targetForcedLang == "" || normalizeLang(subStreams[i].Language) == targetForcedLang) {
				s := subStreams[i]
				chosenSub = &s
				break
			}
		}
	}

	// If audio is NOT in user's preferred language (e.g. OV English with German profile), pick full subtitle in prefSub.
	if chosenSub == nil && prefSub != "" && chosenAudioLang != "" && chosenAudioLang != prefAudio {
		for i := range subStreams {
			if !subStreams[i].IsForced && normalizeLang(subStreams[i].Language) == prefSub {
				s := subStreams[i]
				chosenSub = &s
				break
			}
		}
	}

	return TrackSelection{
		Audio:    chosenAudio,
		Subtitle: chosenSub,
	}
}

func normalizeCodec(c string) string {
	switch strings.ToLower(strings.TrimSpace(c)) {
	case "h265", "hev1", "hvc1", "hevc":
		return "hevc"
	case "avc", "avc1", "x264", "h264":
		return "h264"
	case "av01", "av1":
		return "av1"
	case "dts-hd", "dts-x", "dca", "dts":
		return "dts"
	case "mlp", "truehd":
		return "truehd"
	case "ec-3", "eac3":
		return "eac3"
	case "ac-3", "ac3":
		return "ac3"
	default:
		return strings.ToLower(strings.TrimSpace(c))
	}
}

func normalizeContainer(c string) string {
	c = strings.ToLower(strings.TrimPrefix(strings.TrimSpace(c), "."))
	switch c {
	case "matroska", "mkv":
		return "mkv"
	case "mov", "m4v", "mp4":
		return "mp4"
	default:
		return c
	}
}

func normalizeHDR(h string) string {
	h = strings.ToUpper(strings.TrimSpace(h))
	if h == "" {
		return "SDR"
	}
	return h
}

func normalizeLang(lang string) string {
	switch strings.ToLower(strings.TrimSpace(lang)) {
	case "de", "deu", "ger", "german":
		return "ger"
	case "en", "eng", "english":
		return "eng"
	case "fr", "fra", "fre", "french":
		return "fra"
	case "es", "spa", "spanish":
		return "spa"
	case "it", "ita", "italian":
		return "ita"
	case "ja", "jpn", "japanese":
		return "jpn"
	default:
		return strings.ToLower(strings.TrimSpace(lang))
	}
}

func supportsHDR(caps ClientCapabilities, hdr string) bool {
	if hdr == "SDR" {
		return true
	}
	for _, h := range caps.SupportedHDR {
		if strings.EqualFold(strings.TrimSpace(h), hdr) {
			return true
		}
	}
	return false
}

func containsFold(items []string, needle string) bool {
	return slices.ContainsFunc(items, func(s string) bool {
		return strings.EqualFold(normalizeCodec(s), needle) || strings.EqualFold(strings.TrimSpace(s), needle)
	})
}

func preferredTargetVideo(caps ClientCapabilities) string {
	if containsFold(caps.SupportedVideo, "hevc") && caps.Supports10Bit {
		return "hevc"
	}
	return "h264"
}

func preferredTargetAudio(caps ClientCapabilities) string {
	if containsFold(caps.SupportedAudio, "aac") {
		return "aac"
	}
	if containsFold(caps.SupportedAudio, "opus") {
		return "opus"
	}
	return "aac"
}

func targetAudioOrCopy(audio *StreamInfo, audioOK bool, caps ClientCapabilities) string {
	if audio == nil {
		return ""
	}
	if audioOK {
		return normalizeCodec(audio.Codec)
	}
	return preferredTargetAudio(caps)
}

func targetBitrate(sourceBps, capBps int64) int64 {
	if capBps > 0 {
		return capBps
	}
	if sourceBps > 0 && sourceBps < 20_000_000 {
		return sourceBps
	}
	return 16_000_000
}
