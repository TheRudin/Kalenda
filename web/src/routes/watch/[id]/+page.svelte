<script lang="ts">
	import { onMount } from 'svelte';
	import { page } from '$app/stores';
	import { goto } from '$app/navigation';
	import { apiClient, authHeaders, type DecisionResult, type MediaItem } from '$lib/api/client';
	import { session } from '$lib/stores/session.svelte';
	import VideoPlayer from '$lib/components/VideoPlayer.svelte';

	let item = $state<MediaItem | null>(null);
	let sessionId = $state('');
	let streamUrl = $state('');
	let subtitleUrl = $state('');
	let decision = $state<DecisionResult | null>(null);
	let startOffsetSec = $state(0);
	let errorMsg = $state('');
	let loading = $state(true);

	let mediaId = $derived($page.params.id ?? '');

	function detectWebCapabilities() {
		const videoProbe = document.createElement('video');
		const supportedVideo = ['h264'];
		if (
			videoProbe.canPlayType('video/mp4; codecs="hvc1.1.6.L93.B0"') !== '' ||
			videoProbe.canPlayType('video/mp4; codecs="hev1.1.6.L93.B0"') !== ''
		) {
			supportedVideo.push('hevc');
		}
		const supports10Bit = videoProbe.canPlayType('video/mp4; codecs="hvc1.2.4.L120.90"') !== '';
		return {
			platform: 'web',
			supported_containers: ['mp4', 'fmp4', 'webm'],
			supported_video: supportedVideo,
			supported_audio: ['aac', 'opus', 'mp3'],
			supported_hdr: supports10Bit ? ['SDR', 'HDR10'] : ['SDR'],
			supports_10bit: supports10Bit,
			max_bitrate_bps: 0,
			supports_dv_p7_to_p8: false
		};
	}

	async function negotiateAt(targetItem: MediaItem, startSec: number) {
		const negRes = await apiClient.POST('/api/v1/playback/negotiate', {
			params: { header: authHeaders(session.accessToken) },
			body: {
				media_id: targetItem.id,
				profile_id: session.activeProfile?.id ?? '',
				start_seconds: Math.max(0, startSec),
				capabilities: detectWebCapabilities()
			}
		});
		if (negRes.error || !negRes.data) {
			return null;
		}
		return negRes.data;
	}

	async function handleFastSeek(targetSec: number) {
		if (!item) return null;
		const neg = await negotiateAt(item, targetSec);
		if (!neg) return null;
		sessionId = neg.session_id;
		streamUrl = neg.stream_url;
		subtitleUrl = neg.subtitle_url ?? '';
		decision = neg.decision;
		startOffsetSec = neg.decision.mode === 'DIRECT_PLAY' ? 0 : Math.max(0, targetSec);
		return {
			sessionId: neg.session_id,
			streamUrl: neg.stream_url,
			decision: neg.decision,
			offsetSec: startOffsetSec
		};
	}

	onMount(async () => {
		session.init();
		if (!session.isAuthenticated) {
			goto('/login');
			return;
		}

		const itemRes = await apiClient.GET('/api/v1/library/items/{id}', {
			params: {
				path: { id: mediaId },
				header: authHeaders(session.accessToken),
				query: { profile_id: session.activeProfile?.id || undefined }
			}
		});
		if (itemRes.error || !itemRes.data) {
			errorMsg = 'Medium konnte nicht geladen werden.';
			loading = false;
			return;
		}
		item = itemRes.data;

		const initialResumeSec = item.position_ms > 5000 && !item.is_watched ? item.position_ms / 1000 : 0;
		const neg = await negotiateAt(item, initialResumeSec);

		loading = false;
		if (!neg) {
			errorMsg = 'Wiedergabe konnte nicht gestartet werden.';
			return;
		}
		sessionId = neg.session_id;
		streamUrl = neg.stream_url;
		subtitleUrl = neg.subtitle_url ?? '';
		decision = neg.decision;
		startOffsetSec = neg.decision.mode === 'DIRECT_PLAY' ? 0 : initialResumeSec;
	});
</script>

{#if loading}
	<div class="h-[calc(100dvh-7.5rem)] kalenda-glass rounded-3xl flex flex-col items-center justify-center gap-4">
		<div class="w-11 h-11 rounded-full border-2 border-purple-400 border-t-transparent animate-spin"></div>
		<p class="text-sm font-medium text-purple-100/85">Heimkino wird gestartet…</p>
	</div>
{:else if errorMsg}
	<div class="kalenda-glass rounded-3xl p-10 text-center space-y-4">
		<p class="text-rose-300 font-semibold">{errorMsg}</p>
		<a href="/" class="inline-block kalenda-btn-primary px-5 py-2.5 rounded-xl text-sm font-bold">
			Zurück zur Bibliothek
		</a>
	</div>
{:else if item && decision}
	<VideoPlayer
		{item}
		{sessionId}
		{streamUrl}
		{decision}
		{subtitleUrl}
		initialOffsetSec={startOffsetSec}
		onFastSeek={handleFastSeek}
	/>
{/if}
