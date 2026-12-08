<script lang="ts">
	import { onDestroy, onMount } from 'svelte';
	import { goto } from '$app/navigation';
	import Hls from 'hls.js';
	import {
		apiClient,
		authHeaders,
		type DecisionResult,
		type MediaItem
	} from '$lib/api/client';
	import { session } from '$lib/stores/session.svelte';
	import KalendaLogo from './KalendaLogo.svelte';

	interface FastSeekResult {
		sessionId: string;
		streamUrl: string;
		decision: DecisionResult;
		offsetSec: number;
	}

	interface Props {
		item: MediaItem;
		sessionId: string;
		streamUrl: string;
		decision: DecisionResult;
		subtitleUrl?: string;
		initialOffsetSec?: number;
		onFastSeek?: (targetSec: number) => Promise<FastSeekResult | null>;
	}

	let {
		item,
		sessionId,
		streamUrl,
		decision,
		subtitleUrl = '',
		initialOffsetSec = 0,
		onFastSeek
	}: Props = $props();

	let containerEl: HTMLDivElement | undefined = $state();
	let videoEl: HTMLVideoElement | undefined = $state();
	let timelineEl: HTMLDivElement | undefined = $state();

	let hls: Hls | null = null;
	let overrideSessionId = $state<string | null>(null);
	let overrideMode = $state<string | null>(null);
	let overrideSeekOffsetSec = $state<number | null>(null);

	let activeSessionId = $derived(overrideSessionId ?? sessionId);
	let activeMode = $derived(overrideMode ?? decision.mode);
	let seekOffsetSec = $derived(overrideSeekOffsetSec ?? initialOffsetSec);

	// True full movie/episode duration from ffprobe metadata (never shrinks or recalculates during HLS!)
	let fallbackDurationSec = $state(0);
	let localCurrentSec = $state(0);
	let hlsWindowEndSec = $state(0);
	let bufferedEndAbsSec = $state(0);

	let isPlaying = $state(true);
	let isBuffering = $state(true);
	let isSeekingServer = $state(false);
	let isDragging = $state(false);
	let dragPreviewSec = $state(0);
	let hoverSec = $state<number | null>(null);
	let hoverRatio = $state(0);

	let volume = $state(1);
	let isMuted = $state(false);
	let isFullscreen = $state(false);
	let controlsVisible = $state(true);
	let subtitlesEnabled = $state(true);
	let showSubMenu = $state(false);
	let subtitleDelayMs = $state(0);
	let nextCountdown = $state<number | null>(null);

	let cleanedUp = false;
	let progressTimer: ReturnType<typeof setInterval> | null = null;
	let countdownTimer: ReturnType<typeof setInterval> | null = null;
	let hideTimer: ReturnType<typeof setTimeout> | null = null;
	let seekRequestGen = 0;

	let isDirectPlay = $derived(activeMode === 'DIRECT_PLAY');

	let totalDurationSec = $derived.by(() => {
		if (item.duration_ms > 0) return item.duration_ms / 1000;
		return Math.max(fallbackDurationSec, 1);
	});

	let absoluteTimeSec = $derived.by(() => {
		if (isDragging) return dragPreviewSec;
		const raw = (isDirectPlay ? 0 : seekOffsetSec) + localCurrentSec;
		return Math.min(Math.max(0, raw), totalDurationSec);
	});

	let progressPercent = $derived(
		totalDurationSec > 0 ? Math.min(100, Math.max(0, (absoluteTimeSec / totalDurationSec) * 100)) : 0
	);

	let bufferedPercent = $derived(
		totalDurationSec > 0 ? Math.min(100, Math.max(0, (bufferedEndAbsSec / totalDurationSec) * 100)) : 0
	);

	let backHref = $derived(
		item.type === 'episode' && item.series_id ? `/series/${item.series_id}` : `/item/${item.id}`
	);

	let episodeTag = $derived(
		item.type === 'episode' && item.season_number > 0
			? `Staffel ${item.season_number} · Folge ${item.episode_number}`
			: ''
	);

	let isInIntro = $derived(
		item.intro_end_ms > item.intro_start_ms &&
			absoluteTimeSec * 1000 >= item.intro_start_ms &&
			absoluteTimeSec * 1000 < item.intro_end_ms
	);

	let isInCredits = $derived(
		Boolean(item.next_episode_id) &&
			item.credits_start_ms > 0 &&
			absoluteTimeSec * 1000 >= item.credits_start_ms
	);

	function formatTimecode(sec: number): string {
		if (!Number.isFinite(sec) || sec < 0) return '0:00';
		const total = Math.floor(sec);
		const h = Math.floor(total / 3600);
		const m = Math.floor((total % 3600) / 60);
		const s = total % 60;
		const pad = (n: number) => String(n).padStart(2, '0');
		return h > 0 ? `${h}:${pad(m)}:${pad(s)}` : `${m}:${pad(s)}`;
	}

	function buildAuthedUrl(raw: string): string {
		const sep = raw.includes('?') ? '&' : '?';
		return `${raw}${sep}token=${encodeURIComponent(session.accessToken ?? '')}`;
	}

	function revealControls(keepOpen = false) {
		controlsVisible = true;
		if (hideTimer) clearTimeout(hideTimer);
		if (!keepOpen && isPlaying && !isDragging && !showSubMenu) {
			hideTimer = setTimeout(() => {
				if (isPlaying && !isDragging && !showSubMenu) {
					controlsVisible = false;
				}
			}, 3000);
		}
	}

	function destroyHls() {
		if (hls) {
			hls.destroy();
			hls = null;
		}
	}

	function stopRemoteSession(sid: string, mode: string) {
		if (mode === 'DIRECT_PLAY' || !sid) return;
		const stopUrl = buildAuthedUrl(`/stream/hls/${sid}/stop`);
		const sent = typeof navigator !== 'undefined' && navigator.sendBeacon ? navigator.sendBeacon(stopUrl) : false;
		if (!sent) {
			fetch(stopUrl, { method: 'POST', keepalive: true }).catch(() => {});
		}
	}

	function loadStreamSource(url: string, mode: string, resumeDirectSec = 0) {
		if (!videoEl) return;
		destroyHls();
		const fullUrl = buildAuthedUrl(url);
		const isHLS = url.endsWith('.m3u8');

		if (isHLS && Hls.isSupported()) {
			hls = new Hls({
				enableWorker: true,
				lowLatencyMode: false,
				startPosition: 0,
				xhrSetup: (xhr) => {
					if (session.accessToken) {
						xhr.setRequestHeader('Authorization', `Bearer ${session.accessToken}`);
					}
				}
			});
			hls.loadSource(fullUrl);
			hls.attachMedia(videoEl);
			hls.on(Hls.Events.MANIFEST_PARSED, () => {
				isBuffering = false;
				isSeekingServer = false;
				videoEl?.play().catch(() => {});
			});
			hls.on(Hls.Events.LEVEL_UPDATED, (_evt, data) => {
				if (data?.details?.totalduration) {
					hlsWindowEndSec = data.details.totalduration;
				}
			});
		} else {
			videoEl.src = fullUrl;
			if (resumeDirectSec > 5 && mode === 'DIRECT_PLAY') {
				videoEl.currentTime = resumeDirectSec;
			}
			videoEl.play().catch(() => {});
		}
	}

	async function seekToAbsolute(targetSec: number) {
		if (!videoEl) return;
		const clamped = Math.min(Math.max(0, targetSec), Math.max(0, totalDurationSec - 0.5));
		revealControls();

		if (isDirectPlay) {
			videoEl.currentTime = clamped;
			localCurrentSec = clamped;
			return;
		}

		// For HLS: if target is inside the already-transcoded segment window, seek instantly in-place!
		const windowDuration = Math.max(hlsWindowEndSec, Number.isFinite(videoEl.duration) ? videoEl.duration : 0);
		if (clamped >= seekOffsetSec && clamped <= seekOffsetSec + Math.max(0, windowDuration - 1)) {
			const rel = Math.max(0, clamped - seekOffsetSec);
			videoEl.currentTime = rel;
			localCurrentSec = rel;
			return;
		}

		// Otherwise trigger Server Fast-Seek (-ss before -i) so user can jump anywhere in the movie!
		if (!onFastSeek) return;
		const myGen = ++seekRequestGen;
		isSeekingServer = true;
		isBuffering = true;
		overrideSeekOffsetSec = clamped;
		localCurrentSec = 0;
		hlsWindowEndSec = 0;
		bufferedEndAbsSec = clamped;

		const res = await onFastSeek(clamped);
		if (myGen !== seekRequestGen) return;
		if (!res) {
			isSeekingServer = false;
			isBuffering = false;
			return;
		}

		overrideSessionId = res.sessionId;
		overrideMode = res.decision.mode;
		overrideSeekOffsetSec = res.offsetSec;
		loadStreamSource(res.streamUrl, res.decision.mode, 0);
	}

	function togglePlay() {
		if (!videoEl) return;
		if (videoEl.paused) {
			videoEl.play().catch(() => {});
		} else {
			videoEl.pause();
		}
		revealControls();
	}

	function toggleMute() {
		if (!videoEl) return;
		videoEl.muted = !videoEl.muted;
		isMuted = videoEl.muted;
		revealControls();
	}

	function setVolume(val: number) {
		if (!videoEl) return;
		const v = Math.min(1, Math.max(0, val));
		videoEl.volume = v;
		videoEl.muted = v === 0;
		volume = v;
		isMuted = videoEl.muted;
		revealControls();
	}

	async function toggleFullscreen() {
		if (!containerEl) return;
		try {
			if (document.fullscreenElement) {
				await document.exitFullscreen();
			} else {
				await containerEl.requestFullscreen();
			}
		} catch {
			// Ignore fullscreen denial
		}
		revealControls();
	}

	function toggleSubtitles() {
		if (!videoEl) return;
		subtitlesEnabled = !subtitlesEnabled;
		for (let i = 0; i < videoEl.textTracks.length; i++) {
			videoEl.textTracks[i].mode = subtitlesEnabled ? 'showing' : 'hidden';
		}
		revealControls();
	}

	function adjustSubDelay(deltaMs: number) {
		subtitleDelayMs += deltaMs;
		if (!videoEl) return;
		for (let i = 0; i < videoEl.textTracks.length; i++) {
			const cues = videoEl.textTracks[i].cues;
			if (!cues) continue;
			const deltaSec = deltaMs / 1000;
			for (let j = 0; j < cues.length; j++) {
				cues[j].startTime = Math.max(0, cues[j].startTime + deltaSec);
				cues[j].endTime = Math.max(0.1, cues[j].endTime + deltaSec);
			}
		}
	}

	function calcTimeFromPointer(clientX: number): { sec: number; ratio: number } {
		if (!timelineEl) return { sec: 0, ratio: 0 };
		const rect = timelineEl.getBoundingClientRect();
		const ratio = Math.min(1, Math.max(0, (clientX - rect.left) / Math.max(1, rect.width)));
		return { sec: ratio * totalDurationSec, ratio };
	}

	function onTimelinePointerDown(e: PointerEvent) {
		if (!timelineEl) return;
		timelineEl.setPointerCapture(e.pointerId);
		isDragging = true;
		const { sec, ratio } = calcTimeFromPointer(e.clientX);
		dragPreviewSec = sec;
		hoverSec = sec;
		hoverRatio = ratio;
		revealControls(true);
	}

	function onTimelinePointerMove(e: PointerEvent) {
		const { sec, ratio } = calcTimeFromPointer(e.clientX);
		hoverSec = sec;
		hoverRatio = ratio;
		if (isDragging) {
			dragPreviewSec = sec;
		}
	}

	function onTimelinePointerUp(e: PointerEvent) {
		if (!isDragging) return;
		const { sec } = calcTimeFromPointer(e.clientX);
		isDragging = false;
		dragPreviewSec = sec;
		seekToAbsolute(sec);
	}

	function onKeyDown(e: KeyboardEvent) {
		const tag = (e.target as HTMLElement | null)?.tagName;
		if (tag === 'INPUT' || tag === 'TEXTAREA') return;
		switch (e.key) {
			case ' ':
			case 'k':
			case 'K':
				e.preventDefault();
				togglePlay();
				break;
			case 'ArrowLeft':
			case 'j':
			case 'J':
				e.preventDefault();
				seekToAbsolute(absoluteTimeSec - 10);
				break;
			case 'ArrowRight':
			case 'l':
			case 'L':
				e.preventDefault();
				seekToAbsolute(absoluteTimeSec + 10);
				break;
			case 'ArrowUp':
				e.preventDefault();
				setVolume(volume + 0.1);
				break;
			case 'ArrowDown':
				e.preventDefault();
				setVolume(volume - 0.1);
				break;
			case 'm':
			case 'M':
				e.preventDefault();
				toggleMute();
				break;
			case 'f':
			case 'F':
				e.preventDefault();
				toggleFullscreen();
				break;
			case 'c':
			case 'C':
				if (subtitleUrl) {
					e.preventDefault();
					toggleSubtitles();
				}
				break;
		}
	}

	async function syncProgress(eventType = '') {
		if (!session.activeProfile) return;
		const posMs = Math.floor(absoluteTimeSec * 1000);
		const durMs = Math.floor(totalDurationSec * 1000);
		const isWatched = durMs > 0 && posMs / durMs >= 0.92;

		await apiClient.POST('/api/v1/playback/progress', {
			params: { header: authHeaders(session.accessToken) },
			body: {
				profile_id: session.activeProfile.id,
				media_id: item.id,
				position_ms: posMs,
				is_watched: isWatched,
				event: eventType
			}
		});
	}

	function cleanupSession() {
		if (cleanedUp) return;
		cleanedUp = true;
		if (progressTimer) clearInterval(progressTimer);
		if (countdownTimer) clearInterval(countdownTimer);
		if (hideTimer) clearTimeout(hideTimer);
		destroyHls();
		stopRemoteSession(activeSessionId, activeMode);
	}

	function skipIntro() {
		if (item.intro_end_ms <= 0) return;
		seekToAbsolute(item.intro_end_ms / 1000);
	}

	$effect(() => {
		if (isInCredits && nextCountdown === null && item.next_episode_id) {
			nextCountdown = 10;
			countdownTimer = setInterval(() => {
				if (nextCountdown === null) return;
				if (nextCountdown <= 1) {
					if (countdownTimer) clearInterval(countdownTimer);
					cleanupSession();
					goto(`/watch/${item.next_episode_id}`);
					return;
				}
				nextCountdown -= 1;
			}, 1000);
		}
	});

	onMount(() => {
		if (!videoEl) return;
		const resumeDirect = decision.mode === 'DIRECT_PLAY' && item.position_ms > 5000 && !item.is_watched
			? item.position_ms / 1000
			: 0;
		loadStreamSource(streamUrl, decision.mode, resumeDirect);
		revealControls();

		progressTimer = setInterval(() => {
			syncProgress();
		}, 10_000);

		const onFsChange = () => {
			isFullscreen = Boolean(document.fullscreenElement);
		};
		const onBeforeUnload = () => cleanupSession();
		document.addEventListener('fullscreenchange', onFsChange);
		window.addEventListener('keydown', onKeyDown);
		window.addEventListener('beforeunload', onBeforeUnload);

		return () => {
			document.removeEventListener('fullscreenchange', onFsChange);
			window.removeEventListener('keydown', onKeyDown);
			window.removeEventListener('beforeunload', onBeforeUnload);
		};
	});

	onDestroy(() => {
		syncProgress('playback.stop');
		cleanupSession();
	});
</script>

<!-- svelte-ignore a11y_no_static_element_interactions -->
<div
	bind:this={containerEl}
	onmousemove={() => revealControls()}
	onmouseleave={() => {
		if (isPlaying && !isDragging && !showSubMenu) controlsVisible = false;
	}}
	class="relative w-full {isFullscreen ? 'h-screen rounded-none border-0' : 'h-[calc(100dvh-7.5rem)] min-h-[28rem] rounded-3xl border border-purple-500/25'} bg-[#06030d] overflow-hidden shadow-2xl select-none {controlsVisible ? 'cursor-default' : 'cursor-none'}"
>
	<!-- svelte-ignore a11y_media_has_caption -->
	<video
		bind:this={videoEl}
		playsinline
		onclick={togglePlay}
		ondblclick={toggleFullscreen}
		class="w-full h-full object-contain bg-black"
		ontimeupdate={() => {
			if (!videoEl) return;
			localCurrentSec = videoEl.currentTime || 0;
			if (isDirectPlay && Number.isFinite(videoEl.duration) && videoEl.duration > 0 && item.duration_ms === 0) {
				fallbackDurationSec = videoEl.duration;
			}
			if (videoEl.buffered.length > 0) {
				const end = videoEl.buffered.end(videoEl.buffered.length - 1);
				bufferedEndAbsSec = (isDirectPlay ? 0 : seekOffsetSec) + end;
			}
		}}
		onwaiting={() => (isBuffering = true)}
		onplaying={() => {
			isBuffering = false;
			isSeekingServer = false;
			isPlaying = true;
			revealControls();
		}}
		onpause={() => {
			isPlaying = false;
			controlsVisible = true;
			syncProgress('playback.pause');
		}}
		onplay={() => {
			isPlaying = true;
			syncProgress('playback.start');
		}}
		onended={() => {
			isPlaying = false;
			controlsVisible = true;
			syncProgress('playback.stop');
		}}
	>
		{#if subtitleUrl}
			<track kind="subtitles" src={buildAuthedUrl(`${subtitleUrl}?format=vtt`)} default label="Untertitel" />
		{/if}
	</video>

	<!-- Center Loading / Fast-Seek Indicator -->
	{#if isBuffering || isSeekingServer}
		<div class="absolute inset-0 flex items-center justify-center pointer-events-none">
			<div class="kalenda-glass px-5 py-4 rounded-2xl flex items-center gap-3 border-purple-400/35">
				<div class="w-6 h-6 rounded-full border-2 border-purple-400 border-t-transparent animate-spin"></div>
				<span class="text-xs font-semibold text-purple-100">
					{isSeekingServer ? `Springe zu ${formatTimecode(seekOffsetSec)}…` : 'Lädt…'}
				</span>
			</div>
		</div>
	{:else if !isPlaying}
		<!-- Center Big Play Pill when paused -->
		<button
			type="button"
			onclick={togglePlay}
			aria-label="Wiedergabe fortsetzen"
			class="absolute inset-0 m-auto w-20 h-20 rounded-full bg-purple-600/85 hover:bg-purple-500 text-white shadow-[0_0_40px_rgba(168,85,247,0.55)] backdrop-blur-md border border-purple-300/35 flex items-center justify-center transition-transform hover:scale-105 cursor-pointer"
		>
			<svg viewBox="0 0 24 24" class="w-9 h-9 fill-current translate-x-0.5"><path d="M8 5v14l11-7z" /></svg>
		</button>
	{/if}

	<!-- Top Cinema HUD Bar -->
	<div
		class="absolute top-0 inset-x-0 px-5 py-4 flex items-center justify-between gap-4 bg-gradient-to-b from-[#080412]/90 via-[#080412]/50 to-transparent transition-opacity duration-300 {controlsVisible ? 'opacity-100' : 'opacity-0 pointer-events-none'}"
	>
		<div class="flex items-center gap-3.5 min-w-0">
			<a
				href={backHref}
				onclick={() => cleanupSession()}
				class="px-3.5 py-2 rounded-xl bg-white/10 hover:bg-purple-500/30 border border-white/15 text-xs font-bold text-white backdrop-blur-md transition-colors shrink-0"
			>
				← Zurück
			</a>
			<div class="hidden sm:flex items-center shrink-0">
				<KalendaLogo size={26} />
			</div>
			<div class="min-w-0">
				<h1 class="text-sm sm:text-base font-extrabold text-white truncate leading-tight">{item.title}</h1>
				{#if episodeTag}
					<p class="text-[11px] font-semibold text-purple-300/90">{episodeTag}</p>
				{/if}
			</div>
		</div>

		{#if item.year > 0}
			<span class="hidden sm:inline-flex px-3 py-1 rounded-full bg-white/10 border border-white/10 text-[11px] font-semibold text-purple-200/85 backdrop-blur-md">
				{item.year}
			</span>
		{/if}
	</div>

	<!-- Skip Intro Floating Pill -->
	{#if isInIntro}
		<button
			type="button"
			onclick={skipIntro}
			class="absolute bottom-28 right-6 kalenda-btn-primary px-5 py-2.5 rounded-xl text-sm font-bold tracking-wide shadow-2xl cursor-pointer"
		>
			Intro überspringen →
		</button>
	{/if}

	<!-- Next Episode Countdown Overlay -->
	{#if nextCountdown !== null && item.next_episode_id}
		<div
			class="absolute bottom-28 right-6 kalenda-glass rounded-2xl p-4 w-72 border-purple-400/40 shadow-2xl space-y-3"
		>
			<p class="text-xs uppercase tracking-widest text-purple-300 font-bold">
				Nächste Folge in {nextCountdown}s
			</p>
			<div class="flex gap-2">
				<button
					type="button"
					onclick={() => {
						cleanupSession();
						goto(`/watch/${item.next_episode_id}`);
					}}
					class="flex-1 kalenda-btn-primary px-3 py-2 rounded-xl text-xs font-bold cursor-pointer"
				>
					Jetzt abspielen
				</button>
				<button
					type="button"
					onclick={() => {
						if (countdownTimer) clearInterval(countdownTimer);
						nextCountdown = null;
					}}
					class="px-3 py-2 rounded-xl text-xs bg-white/10 hover:bg-white/20 text-white cursor-pointer"
				>
					Abbrechen
				</button>
			</div>
		</div>
	{/if}

	<!-- Bottom Kalenda Cinema Control Dock -->
	<div
		class="absolute bottom-0 inset-x-0 px-5 pt-10 pb-4 bg-gradient-to-t from-[#070312]/95 via-[#070312]/80 to-transparent transition-opacity duration-300 {controlsVisible ? 'opacity-100' : 'opacity-0 pointer-events-none'}"
	>
		<div class="space-y-3">
			<!-- Full-Duration Interactive Scrubbing Timeline -->
			<div class="relative pt-3 pb-1">
				{#if hoverSec !== null}
					<div
						class="absolute -top-6 -translate-x-1/2 px-2.5 py-0.5 rounded-lg bg-[#160d2c]/95 border border-purple-400/40 text-[11px] font-mono font-bold text-purple-100 shadow-lg pointer-events-none"
						style="left: {Math.min(96, Math.max(4, hoverRatio * 100))}%"
					>
						{formatTimecode(hoverSec)}
					</div>
				{/if}

				<div
					bind:this={timelineEl}
					role="slider"
					tabindex="0"
					aria-label="Wiedergabeposition"
					aria-valuemin={0}
					aria-valuemax={Math.round(totalDurationSec)}
					aria-valuenow={Math.round(absoluteTimeSec)}
					onpointerdown={onTimelinePointerDown}
					onpointermove={onTimelinePointerMove}
					onpointerup={onTimelinePointerUp}
					onpointerleave={() => {
						if (!isDragging) hoverSec = null;
					}}
					class="group relative h-4 flex items-center cursor-pointer touch-none"
				>
					<!-- Track -->
					<div class="relative w-full h-1.5 group-hover:h-2 rounded-full bg-white/15 overflow-hidden transition-all">
						<!-- Buffered -->
						<div
							class="absolute inset-y-0 left-0 bg-purple-300/30 rounded-full"
							style="width: {bufferedPercent}%"
						></div>
						<!-- Progress -->
						<div
							class="absolute inset-y-0 left-0 bg-gradient-to-r from-purple-500 via-fuchsia-500 to-indigo-400 rounded-full"
							style="width: {progressPercent}%"
						></div>
					</div>
					<!-- Glowing Thumb -->
					<div
						class="absolute top-1/2 -translate-y-1/2 -translate-x-1/2 w-3.5 h-3.5 rounded-full bg-white shadow-[0_0_12px_rgba(192,132,252,0.95)] ring-2 ring-purple-500 transition-transform {isDragging ? 'scale-125' : 'scale-0 group-hover:scale-100'}"
						style="left: {progressPercent}%"
					></div>
				</div>
			</div>

			<!-- Transport Controls Row -->
			<div class="flex items-center justify-between gap-3">
				<div class="flex items-center gap-2 sm:gap-3">
					<!-- Play / Pause -->
					<button
						type="button"
						onclick={togglePlay}
						aria-label={isPlaying ? 'Pausieren' : 'Abspielen'}
						class="w-10 h-10 rounded-xl kalenda-btn-primary flex items-center justify-center cursor-pointer shrink-0"
					>
						{#if isPlaying}
							<svg viewBox="0 0 24 24" class="w-5 h-5 fill-current"><path d="M6 5h4v14H6zm8 0h4v14h-4z" /></svg>
						{:else}
							<svg viewBox="0 0 24 24" class="w-5 h-5 fill-current translate-x-0.5"><path d="M8 5v14l11-7z" /></svg>
						{/if}
					</button>

					<!-- Seek -10s / +10s -->
					<button
						type="button"
						onclick={() => seekToAbsolute(absoluteTimeSec - 10)}
						aria-label="10 Sekunden zurück"
						class="px-2.5 py-2 rounded-xl bg-white/10 hover:bg-purple-500/30 border border-white/10 text-xs font-bold text-white transition-colors cursor-pointer"
					>
						-10s
					</button>
					<button
						type="button"
						onclick={() => seekToAbsolute(absoluteTimeSec + 10)}
						aria-label="10 Sekunden vor"
						class="px-2.5 py-2 rounded-xl bg-white/10 hover:bg-purple-500/30 border border-white/10 text-xs font-bold text-white transition-colors cursor-pointer"
					>
						+10s
					</button>

					<!-- Volume -->
					<div class="hidden sm:flex items-center gap-2 pl-1">
						<button
							type="button"
							onclick={toggleMute}
							aria-label={isMuted ? 'Ton aktivieren' : 'Stummschalten'}
							class="w-8 h-8 rounded-lg bg-white/10 hover:bg-white/20 flex items-center justify-center text-white cursor-pointer"
						>
							{#if isMuted || volume === 0}
								<svg viewBox="0 0 24 24" class="w-4 h-4 fill-current"><path d="M16.5 12c0-1.77-1.02-3.29-2.5-4.03v2.21l2.45 2.45c.03-.2.05-.41.05-.63zm2.5 0c0 .94-.2 1.82-.54 2.64l1.51 1.51C20.63 14.91 21 13.5 21 12c0-4.28-2.99-7.86-7-8.77v2.06c2.89.86 5 3.54 5 6.71zM4.27 3L3 4.27 7.73 9H3v6h4l5 5v-6.73l4.25 4.25c-.67.52-1.42.93-2.25 1.18v2.06c1.38-.31 2.63-.95 3.69-1.81L19.73 21 21 19.73l-9-9L4.27 3zM12 4L9.91 6.09 12 8.18V4z" /></svg>
							{:else}
								<svg viewBox="0 0 24 24" class="w-4 h-4 fill-current"><path d="M3 9v6h4l5 5V4L7 9H3zm13.5 3c0-1.77-1.02-3.29-2.5-4.03v8.05c1.48-.73 2.5-2.25 2.5-4.02zM14 3.23v2.06c2.89.86 5 3.54 5 6.71s-2.11 5.85-5 6.71v2.06c4.01-.91 7-4.49 7-8.77s-2.99-7.86-7-8.77z" /></svg>
							{/if}
						</button>
						<input
							type="range"
							min="0"
							max="1"
							step="0.05"
							value={isMuted ? 0 : volume}
							oninput={(e) => setVolume(Number((e.target as HTMLInputElement).value))}
							aria-label="Lautstärke"
							class="w-20 accent-purple-500 cursor-pointer"
						/>
					</div>

					<!-- True Time Display (Elapsed / True Full Duration) -->
					<div class="pl-1 text-xs sm:text-sm font-mono tabular-nums text-white/95">
						<span>{formatTimecode(absoluteTimeSec)}</span>
						<span class="text-purple-300/60 mx-1">/</span>
						<span class="text-purple-200/80">{formatTimecode(totalDurationSec)}</span>
					</div>
				</div>

				<!-- Right Controls: Subtitles + Fullscreen -->
				<div class="flex items-center gap-2 relative">
					{#if subtitleUrl}
						<button
							type="button"
							onclick={() => (showSubMenu = !showSubMenu)}
							class="px-3 py-2 rounded-xl border text-xs font-bold transition-colors cursor-pointer {subtitlesEnabled ? 'bg-purple-500/30 border-purple-400/50 text-purple-100' : 'bg-white/10 border-white/10 text-white/75'}"
						>
							CC
						</button>
						{#if showSubMenu}
							<div class="absolute bottom-12 right-12 kalenda-glass rounded-2xl p-3.5 w-60 border-purple-400/35 shadow-2xl space-y-3">
								<div class="flex items-center justify-between">
									<span class="text-xs font-bold text-white">Untertitel</span>
									<button
										type="button"
										onclick={toggleSubtitles}
										class="px-2.5 py-1 rounded-lg text-[11px] font-bold cursor-pointer {subtitlesEnabled ? 'bg-purple-500 text-white' : 'bg-white/15 text-purple-200'}"
									>
										{subtitlesEnabled ? 'Aktiv' : 'Aus'}
									</button>
								</div>
								<div class="flex items-center justify-between gap-2 text-xs">
									<span class="text-purple-200/75">Timing:</span>
									<div class="flex items-center gap-1">
										<button type="button" onclick={() => adjustSubDelay(-100)} class="px-2 py-1 rounded bg-white/10 hover:bg-purple-500/40 text-white cursor-pointer">-100ms</button>
										<span class="font-mono text-purple-200 min-w-[3.4rem] text-center">{subtitleDelayMs >= 0 ? `+${subtitleDelayMs}` : subtitleDelayMs}ms</span>
										<button type="button" onclick={() => adjustSubDelay(100)} class="px-2 py-1 rounded bg-white/10 hover:bg-purple-500/40 text-white cursor-pointer">+100ms</button>
									</div>
								</div>
							</div>
						{/if}
					{/if}

					<button
						type="button"
						onclick={toggleFullscreen}
						aria-label={isFullscreen ? 'Vollbild beenden' : 'Vollbild'}
						class="w-10 h-10 rounded-xl bg-white/10 hover:bg-purple-500/30 border border-white/10 flex items-center justify-center text-white transition-colors cursor-pointer"
					>
						{#if isFullscreen}
							<svg viewBox="0 0 24 24" class="w-5 h-5 fill-current"><path d="M5 16h3v3h2v-5H5v2zm3-8H5v2h5V5H8v3zm6 11h2v-3h3v-2h-5v5zm2-11V5h-2v5h5V8h-3z" /></svg>
						{:else}
							<svg viewBox="0 0 24 24" class="w-5 h-5 fill-current"><path d="M7 14H5v5h5v-2H7v-3zm-2-4h2V7h3V5H5v5zm12 7h-3v2h5v-5h-2v3zM14 5v2h3v3h2V5h-5z" /></svg>
						{/if}
					</button>
				</div>
			</div>
		</div>
	</div>
</div>
