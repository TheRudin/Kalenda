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
	let errorMsg = $state('');
	let loading = $state(true);

	let mediaId = $derived($page.params.id ?? '');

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

		const videoProbe = document.createElement('video');
		const supportedVideo = ['h264'];
		if (
			videoProbe.canPlayType('video/mp4; codecs="hvc1.1.6.L93.B0"') !== '' ||
			videoProbe.canPlayType('video/mp4; codecs="hev1.1.6.L93.B0"') !== ''
		) {
			supportedVideo.push('hevc');
		}
		const supports10Bit = videoProbe.canPlayType('video/mp4; codecs="hvc1.2.4.L120.90"') !== '';

		const negRes = await apiClient.POST('/api/v1/playback/negotiate', {
			params: { header: authHeaders(session.accessToken) },
			body: {
				media_id: item.id,
				profile_id: session.activeProfile?.id ?? '',
				start_seconds: item.position_ms > 5000 && !item.is_watched ? item.position_ms / 1000 : 0,
				capabilities: {
					platform: 'web',
					supported_containers: ['mp4', 'fmp4', 'webm'],
					supported_video: supportedVideo,
					supported_audio: ['aac', 'opus', 'mp3'],
					supported_hdr: supports10Bit ? ['SDR', 'HDR10'] : ['SDR'],
					supports_10bit: supports10Bit,
					max_bitrate_bps: 0,
					supports_dv_p7_to_p8: false
				}
			}
		});

		loading = false;
		if (negRes.error || !negRes.data) {
			errorMsg = 'Playback-Negotiation fehlgeschlagen.';
			return;
		}
		sessionId = negRes.data.session_id;
		streamUrl = negRes.data.stream_url;
		subtitleUrl = negRes.data.subtitle_url ?? '';
		decision = negRes.data.decision;
	});
</script>

{#if loading}
	<div class="h-[75dvh] kalenda-glass rounded-3xl flex flex-col items-center justify-center gap-3">
		<div class="w-10 h-10 rounded-full border-2 border-purple-400 border-t-transparent animate-spin"></div>
		<p class="text-sm text-purple-200/80">Wiedergabe wird gestartet…</p>
	</div>
{:else if errorMsg}
	<div class="kalenda-glass rounded-3xl p-10 text-center space-y-4">
		<p class="text-rose-300 font-semibold">{errorMsg}</p>
		<a href="/" class="inline-block kalenda-btn-primary px-5 py-2.5 rounded-xl text-sm font-bold">
			Zurück zur Bibliothek
		</a>
	</div>
{:else if item && decision}
	<VideoPlayer {item} {sessionId} {streamUrl} {decision} {subtitleUrl} />
{/if}
