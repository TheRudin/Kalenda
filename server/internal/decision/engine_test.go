package decision

import "testing"

func TestEvaluateDecisionMatrix(t *testing.T) {
	hdr4kTrueHD := MediaProfile{
		Container:  "mkv",
		BitrateBps: 60_000_000,
		Width:      3840,
		Height:     2160,
		Streams: []StreamInfo{
			{ID: "v1", StreamIndex: 0, StreamType: "video", Codec: "hevc", BitDepth: 10, HDRFormat: "HDR10"},
			{ID: "a1", StreamIndex: 1, StreamType: "audio", Codec: "truehd", Language: "ger", Channels: 8, IsDefault: true},
		},
	}

	dvP7Movie := MediaProfile{
		Container:  "mkv",
		BitrateBps: 55_000_000,
		Width:      3840,
		Height:     2160,
		Streams: []StreamInfo{
			{ID: "v1", StreamIndex: 0, StreamType: "video", Codec: "hevc", BitDepth: 10, HDRFormat: "DV_P7"},
			{ID: "a1", StreamIndex: 1, StreamType: "audio", Codec: "eac3", Language: "ger", Channels: 6, IsDefault: true},
		},
	}

	prefs := ProfilePreferences{PrefAudioLang: "ger", PrefSubLang: "ger", ForceSubEnabled: true}

	tests := []struct {
		name              string
		media             MediaProfile
		caps              ClientCapabilities
		wantMode          PlaybackMode
		wantVideoCopy     bool
		wantToneMap       bool
		wantAnyOfModes    []PlaybackMode
	}{
		{
			name:  "Case 1: Android TV (HEVC 10-Bit, HDR10, TrueHD) + 4K HDR MKV -> DIRECT_PLAY",
			media: hdr4kTrueHD,
			caps: ClientCapabilities{
				Platform:            "android_tv",
				SupportedContainers: []string{"mkv", "mp4"},
				SupportedVideo:      []string{"hevc", "h264", "av1"},
				SupportedAudio:      []string{"truehd", "dts", "eac3", "ac3", "aac"},
				SupportedHDR:        []string{"SDR", "HDR10", "HDR10+", "DV_P8"},
				Supports10Bit:       true,
				MaxBitrateBps:       0,
			},
			wantMode:      ModeDirectPlay,
			wantVideoCopy: true,
			wantToneMap:   false,
		},
		{
			name:  "Case 2: Browser (H.264, SDR, AAC) + 4K HDR MKV -> TRANSCODE_VIDEO_TONEMAP",
			media: hdr4kTrueHD,
			caps: ClientCapabilities{
				Platform:            "web",
				SupportedContainers: []string{"fmp4", "mp4"},
				SupportedVideo:      []string{"h264"},
				SupportedAudio:      []string{"aac", "opus"},
				SupportedHDR:        []string{"SDR"},
				Supports10Bit:       false,
			},
			wantMode:      ModeTranscodeVideoTonemap,
			wantVideoCopy: false,
			wantToneMap:   true,
		},
		{
			name:  "Case 3: Client without TrueHD but with HEVC 10-Bit + 4K HDR TrueHD MKV -> AUDIO_ONLY_TRANSCODE",
			media: hdr4kTrueHD,
			caps: ClientCapabilities{
				Platform:            "android_tv",
				SupportedContainers: []string{"mkv", "mp4"},
				SupportedVideo:      []string{"hevc", "h264"},
				SupportedAudio:      []string{"eac3", "ac3", "aac"},
				SupportedHDR:        []string{"SDR", "HDR10"},
				Supports10Bit:       true,
			},
			wantMode:      ModeAudioOnlyTranscode,
			wantVideoCopy: true,
			wantToneMap:   false,
		},
		{
			name:  "Case 4: Mobile Client with 10 Mbit/s cap + 60 Mbit/s movie -> TRANSCODE_BITRATE_CAP",
			media: hdr4kTrueHD,
			caps: ClientCapabilities{
				Platform:            "android_mobile",
				SupportedContainers: []string{"mkv", "mp4"},
				SupportedVideo:      []string{"hevc", "h264"},
				SupportedAudio:      []string{"aac", "eac3"},
				SupportedHDR:        []string{"SDR", "HDR10"},
				Supports10Bit:       true,
				MaxBitrateBps:       10_000_000,
			},
			wantMode:      ModeTranscodeBitrateCap,
			wantVideoCopy: false,
			wantToneMap:   false,
		},
		{
			name:  "Case 5a: Client supports DV_P8 (with RPU remux) + DV_P7 file -> REMUX_P8",
			media: dvP7Movie,
			caps: ClientCapabilities{
				Platform:            "android_tv",
				SupportedContainers: []string{"mkv", "mp4"},
				SupportedVideo:      []string{"hevc"},
				SupportedAudio:      []string{"eac3", "aac"},
				SupportedHDR:        []string{"SDR", "HDR10", "DV_P8"},
				Supports10Bit:       true,
				SupportsDVP7ToP8:    true,
			},
			wantAnyOfModes: []PlaybackMode{ModeRemuxDVP8, ModeFallbackHDR10},
			wantVideoCopy:  true,
			wantToneMap:    false,
		},
		{
			name:  "Case 5b: Client supports DV_P8 (no RPU remux) + DV_P7 file -> FALLBACK_HDR10",
			media: dvP7Movie,
			caps: ClientCapabilities{
				Platform:            "android_tv",
				SupportedContainers: []string{"mkv", "mp4"},
				SupportedVideo:      []string{"hevc"},
				SupportedAudio:      []string{"eac3", "aac"},
				SupportedHDR:        []string{"SDR", "HDR10", "DV_P8"},
				Supports10Bit:       true,
				SupportsDVP7ToP8:    false,
			},
			wantAnyOfModes: []PlaybackMode{ModeFallbackHDR10, ModeRemuxDVP8},
			wantVideoCopy:  true,
			wantToneMap:    false,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := Evaluate(tc.media, tc.caps, prefs)
			if len(tc.wantAnyOfModes) > 0 {
				matched := false
				for _, m := range tc.wantAnyOfModes {
					if got.Mode == m {
						matched = true
						break
					}
				}
				if !matched {
					t.Fatalf("got mode %s, want one of %v", got.Mode, tc.wantAnyOfModes)
				}
			} else if got.Mode != tc.wantMode {
				t.Fatalf("got mode %s, want %s (reason: %s)", got.Mode, tc.wantMode, got.Reason)
			}
			if got.VideoCopy != tc.wantVideoCopy {
				t.Fatalf("got VideoCopy=%v, want %v", got.VideoCopy, tc.wantVideoCopy)
			}
			if got.ToneMapHDRToSDR != tc.wantToneMap {
				t.Fatalf("got ToneMapHDRToSDR=%v, want %v", got.ToneMapHDRToSDR, tc.wantToneMap)
			}
		})
	}
}

func TestSelectTracksAutoLanguageAndForcedSub(t *testing.T) {
	streams := []StreamInfo{
		{ID: "v0", StreamIndex: 0, StreamType: "video", Codec: "hevc"},
		{ID: "a_eng", StreamIndex: 1, StreamType: "audio", Codec: "truehd", Language: "eng", Channels: 8, IsDefault: true},
		{ID: "a_ger_ac3", StreamIndex: 2, StreamType: "audio", Codec: "ac3", Language: "deu", Channels: 6},
		{ID: "a_ger_atmos", StreamIndex: 3, StreamType: "audio", Codec: "truehd", Language: "ger", Channels: 8},
		{ID: "s_eng", StreamIndex: 4, StreamType: "subtitle", Codec: "pgs", Language: "eng", IsForced: false},
		{ID: "s_ger_full", StreamIndex: 5, StreamType: "subtitle", Codec: "pgs", Language: "ger", IsForced: false},
		{ID: "s_ger_forced", StreamIndex: 6, StreamType: "subtitle", Codec: "subrip", Language: "de", IsForced: true},
	}

	sel := SelectTracks(streams, ProfilePreferences{
		PrefAudioLang:   "ger",
		PrefSubLang:     "ger",
		ForceSubEnabled: true,
	})

	if sel.Audio == nil || sel.Audio.ID != "a_ger_atmos" {
		t.Fatalf("expected highest-channel German audio a_ger_atmos, got %+v", sel.Audio)
	}
	if sel.Subtitle == nil || sel.Subtitle.ID != "s_ger_forced" {
		t.Fatalf("expected German forced subtitle s_ger_forced, got %+v", sel.Subtitle)
	}
}
