<script lang="ts">
	import { onDestroy, onMount } from 'svelte';
	import { goto } from '$app/navigation';
	import Hls from 'hls.js';
	import {
		apiClient,
		authHeaders,
		formatBitrate,
		type DecisionResult,
		type MediaItem
	} from '$lib/api/client';
	import { session } from '$lib/stores/session.svelte';

	interface Props {
		item: MediaItem;
		sessionId: string;
		streamUrl: string;
		decision: DecisionResult;
		subtitleUrl?: string;
	}

	let { item, sessionId, streamUrl, decision, subtitleUrl = '' }: Props = $props();

	let videoEl: HTMLVideoElement | undefined = $state();
	let hls: Hls | null = null;
	let showStats = $state(false);
	let subtitleDelayMs = $state(0);
	let currentTimeSec = $state(0);
	let durationSec = $state(0);
	let nextCountdown = $state<number | null>(null);
	let cleanedUp = false;
	let progressTimer: ReturnType<typeof setInterval> | null = null;
	let countdownTimer: ReturnType<typeof setInterval> | null = null;

	let isInIntro = $derived(
		item.intro_end_ms > item.intro_start_ms &&
			currentTimeSec * 1000 >= item.intro_start_ms &&
			currentTimeSec * 1000 < item.intro_end_ms
	);

	let isInCredits = $derived(
		Boolean(item.next_episode_id) &&
			item.credits_start_ms > 0 &&
			currentTimeSec * 1000 >= item.credits_start_ms
	);

	function buildAuthedUrl(raw: string): string {
		const sep = raw.includes('?') ? '&' : '?';
		return `${raw}${sep}token=${encodeURIComponent(session.accessToken ?? '')}`;
	}

	async function syncProgress(eventType = '') {
		if (!videoEl || !session.activeProfile) return;
		const posMs = Math.floor((videoEl.currentTime || 0) * 1000);
		const durMs = item.duration_ms || Math.floor((videoEl.duration || 0) * 1000);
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
		if (hls) {
			hls.destroy();
			hls = null;
		}
		if (decision.mode !== 'DIRECT_PLAY' && sessionId) {
			const stopUrl = buildAuthedUrl(`/stream/hls/${sessionId}/stop`);
			const sent = typeof navigator !== 'undefined' && navigator.sendBeacon ? navigator.sendBeacon(stopUrl) : false;
			if (!sent) {
				fetch(stopUrl, { method: 'POST', keepalive: true }).catch(() => {});
			}
		}
	}

	function skipIntro() {
		if (!videoEl || item.intro_end_ms <= 0) return;
		videoEl.currentTime = item.intro_end_ms / 1000;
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
		const fullUrl = buildAuthedUrl(streamUrl);
		const isHLS = streamUrl.endsWith('.m3u8');

		if (isHLS && Hls.isSupported()) {
			hls = new Hls({
				enableWorker: true,
				lowLatencyMode: false,
				xhrSetup: (xhr) => {
					if (session.accessToken) {
						xhr.setRequestHeader('Authorization', `Bearer ${session.accessToken}`);
					}
				}
			});
			hls.loadSource(fullUrl);
			hls.attachMedia(videoEl);
			hls.on(Hls.Events.MANIFEST_PARSED, () => {
				if (item.position_ms > 5000 && decision.mode === 'DIRECT_PLAY') {
					videoEl!.currentTime = item.position_ms / 1000;
				}
				videoEl?.play().catch(() => {});
			});
		} else {
			videoEl.src = fullUrl;
			if (item.position_ms > 5000) {
				videoEl.currentTime = item.position_ms / 1000;
			}
			videoEl.play().catch(() => {});
		}

		progressTimer = setInterval(() => {
			syncProgress();
		}, 10_000);

		const onBeforeUnload = () => cleanupSession();
		window.addEventListener('beforeunload', onBeforeUnload);
		return () => window.removeEventListener('beforeunload', onBeforeUnload);
	});

	onDestroy(() => {
		syncProgress('playback.stop');
		cleanupSession();
	});
</script>

<div class="relative w-full h-[calc(100dvh-7.5rem)] min-h-[26rem] bg-black rounded-2xl overflow-hidden border border-purple-500/20 shadow-2xl">
	<!-- svelte-ignore a11y_media_has_caption -->
	<video
		bind:this={videoEl}
		controls
		playsinline
		class="w-full h-full object-contain bg-black"
		ontimeupdate={() => {
			currentTimeSec = videoEl?.currentTime ?? 0;
			durationSec = videoEl?.duration ?? 0;
		}}
		onpause={() => syncProgress('playback.pause')}
		onplay={() => syncProgress('playback.start')}
		onended={() => syncProgress('playback.stop')}
	>
		{#if subtitleUrl}
			<track kind="subtitles" src={buildAuthedUrl(`${subtitleUrl}?format=vtt`)} default label="Untertitel" />
		{/if}
	</video>

	<!-- Top Cinema HUD Bar -->
	<div
		class="absolute top-0 inset-x-0 p-4 flex items-center justify-between gap-4 bg-gradient-to-b from-black/85 via-black/45 to-transparent pointer-events-none"
	>
		<div class="flex items-center gap-3 pointer-events-auto">
			<a
				href={`/item/${item.id}`}
				onclick={() => cleanupSession()}
				class="px-3.5 py-2 rounded-xl bg-white/10 hover:bg-white/20 text-xs font-semibold text-white backdrop-blur-md transition-colors"
			>
				← Zurück
			</a>
			<div>
				<h1 class="text-sm sm:text-base font-bold text-white leading-tight">{item.title}</h1>
				<p class="text-[11px] text-purple-200/80 flex items-center gap-2">
					<span
						class="inline-flex items-center gap-1 px-2 py-0.5 rounded-full text-[10px] font-bold uppercase tracking-wider {decision.mode === 'DIRECT_PLAY' ? 'bg-emerald-500/20 text-emerald-300 border border-emerald-400/30' : 'bg-purple-500/25 text-purple-200 border border-purple-400/35'}"
					>
						{decision.mode.replaceAll('_', ' ')}
					</span>
					{#if decision.tone_map_hdr_to_sdr}
						<span class="text-amber-300">Vulkan HDR→SDR Tone Mapping</span>
					{/if}
				</p>
			</div>
		</div>

		<div class="flex items-center gap-2 pointer-events-auto">
			<!-- Subtitle Delay Control (± ms) -->
			<div class="flex items-center gap-1 bg-black/65 border border-white/15 rounded-xl px-2 py-1.5 backdrop-blur-md text-xs">
				<span class="hidden md:inline text-purple-200/70 mr-1">Sub Delay:</span>
				<button
					type="button"
					onclick={() => adjustSubDelay(-100)}
					class="px-1.5 py-0.5 rounded bg-white/10 hover:bg-purple-500/40 text-white"
				>
					-100ms
				</button>
				<span class="font-mono text-purple-200 min-w-[4.2rem] text-center">
					{subtitleDelayMs >= 0 ? `+${subtitleDelayMs}` : subtitleDelayMs}ms
				</span>
				<button
					type="button"
					onclick={() => adjustSubDelay(100)}
					class="px-1.5 py-0.5 rounded bg-white/10 hover:bg-purple-500/40 text-white"
				>
					+100ms
				</button>
			</div>

			<button
				type="button"
				onclick={() => (showStats = !showStats)}
				class="px-3 py-1.5 rounded-xl text-xs font-semibold border transition-colors backdrop-blur-md {showStats ? 'bg-purple-600/80 border-purple-300/50 text-white' : 'bg-black/65 border-white/15 text-purple-100 hover:bg-white/15'}"
			>
				Stats for Nerds
			</button>
		</div>
	</div>

	<!-- Stats for Nerds Telemetry Overlay -->
	{#if showStats}
		<aside
			class="absolute top-20 right-4 w-80 rounded-2xl bg-black/82 border border-purple-500/40 p-4 text-xs font-mono text-purple-100 backdrop-blur-xl shadow-2xl space-y-1.5"
		>
			<div class="flex justify-between items-center pb-1.5 mb-1.5 border-b border-white/10">
				<span class="font-bold text-purple-300 uppercase tracking-wider">Kalenda Telemetry</span>
				<span class="text-[10px] text-purple-300/70">Stage {decision.stage}/4</span>
			</div>
			<div class="flex justify-between">
				<span class="text-purple-300/65">Mode:</span>
				<span class="font-semibold text-white">{decision.mode}</span>
			</div>
			<div class="flex justify-between">
				<span class="text-purple-300/65">Video:</span>
				<span>{decision.video_copy ? 'COPY (Zero-Encode)' : decision.target_video_codec.toUpperCase()}</span>
			</div>
			<div class="flex justify-between">
				<span class="text-purple-300/65">Audio:</span>
				<span>{decision.audio_copy ? 'COPY (Passthrough)' : decision.target_audio_codec.toUpperCase()}</span>
			</div>
			<div class="flex justify-between">
				<span class="text-purple-300/65">Tone Map:</span>
				<span>{decision.tone_map_hdr_to_sdr ? 'HDR → SDR (libplacebo)' : 'Native / Off'}</span>
			</div>
			<div class="flex justify-between">
				<span class="text-purple-300/65">Bitrate:</span>
				<span>{formatBitrate(decision.target_bitrate_bps || item.bitrate_bps)}</span>
			</div>
			<div class="flex justify-between">
				<span class="text-purple-300/65">Resolution:</span>
				<span>{item.width}×{item.height} ({item.container.toUpperCase()})</span>
			</div>
			<div class="flex justify-between">
				<span class="text-purple-300/65">Time:</span>
				<span>{Math.floor(currentTimeSec)}s / {Math.floor(durationSec || item.duration_ms / 1000)}s</span>
			</div>
			<p class="pt-1.5 text-[10px] text-purple-300/75 leading-relaxed border-t border-white/10">
				{decision.reason.charAt(0).toUpperCase() + decision.reason.slice(1)}
			</p>
		</aside>
	{/if}

	<!-- Skip Intro Floating Pill (MKV Chapters) -->
	{#if isInIntro}
		<button
			type="button"
			onclick={skipIntro}
			class="absolute bottom-24 right-6 kalenda-btn-primary px-5 py-2.5 rounded-xl text-sm font-bold tracking-wide"
		>
			Intro überspringen →
		</button>
	{/if}

	<!-- Next Episode Countdown Overlay -->
	{#if nextCountdown !== null && item.next_episode_id}
		<div
			class="absolute bottom-24 right-6 kalenda-glass rounded-2xl p-4 w-72 border-purple-400/40 shadow-2xl space-y-3"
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
					class="flex-1 kalenda-btn-primary px-3 py-2 rounded-xl text-xs font-bold"
				>
					Jetzt abspielen
				</button>
				<button
					type="button"
					onclick={() => {
						if (countdownTimer) clearInterval(countdownTimer);
						nextCountdown = null;
					}}
					class="px-3 py-2 rounded-xl text-xs bg-white/10 hover:bg-white/20 text-white"
				>
					Abbrechen
				</button>
			</div>
		</div>
	{/if}
</div>
