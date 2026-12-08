<script lang="ts">
	import { onMount } from 'svelte';
	import { page } from '$app/stores';
	import { goto } from '$app/navigation';
	import { apiClient, authHeaders, formatDuration, type MediaItem } from '$lib/api/client';
	import { session } from '$lib/stores/session.svelte';
	import KalendaLogo from '$lib/components/KalendaLogo.svelte';
	import RematchDialog from '$lib/components/RematchDialog.svelte';

	let item = $state<MediaItem | null>(null);
	let loading = $state(true);
	let errorMsg = $state('');
	let rematchDialog: RematchDialog | undefined = $state();

	let itemId = $derived($page.params.id ?? '');

	async function loadItem() {
		loading = true;
		errorMsg = '';
		const { data, error, response } = await apiClient.GET('/api/v1/library/items/{id}', {
			params: {
				path: { id: itemId },
				header: authHeaders(session.accessToken),
				query: { profile_id: session.activeProfile?.id || undefined }
			}
		});
		loading = false;
		if (response?.status === 403) {
			errorMsg = 'Dieser Inhalt überschreitet das FSK-Limit des aktiven Profils.';
			return;
		}
		if (error || !data) {
			errorMsg = 'Titel nicht gefunden.';
			return;
		}
		item = data;
	}

	async function toggleWatched() {
		if (!item || !session.activeProfile) return;
		const nextWatched = !item.is_watched;
		const { data } = await apiClient.POST('/api/v1/playback/progress', {
			params: { header: authHeaders(session.accessToken) },
			body: {
				profile_id: session.activeProfile.id,
				media_id: item.id,
				position_ms: nextWatched ? item.duration_ms : 0,
				is_watched: nextWatched,
				event: ''
			}
		});
		if (data && item) {
			item = { ...item, is_watched: data.is_watched, position_ms: data.position_ms };
		}
	}

	onMount(async () => {
		session.init();
		if (!session.isAuthenticated) {
			goto('/login');
			return;
		}
		await loadItem();
	});
</script>

{#if loading}
	<div class="h-96 rounded-3xl bg-purple-950/30 border border-purple-500/15 animate-pulse"></div>
{:else if errorMsg}
	<div class="kalenda-glass rounded-3xl p-10 text-center space-y-4">
		<p class="text-rose-300 font-semibold">{errorMsg}</p>
		<a href="/" class="inline-block kalenda-btn-primary px-5 py-2.5 rounded-xl text-sm font-bold">
			Zurück zur Bibliothek
		</a>
	</div>
{:else if item}
	<section class="relative overflow-hidden rounded-3xl border border-purple-500/20 bg-[#120c22] p-6 sm:p-12 shadow-2xl">
		{#if item.backdrop_path || item.poster_path}
			<img
				src={item.backdrop_path || item.poster_path}
				alt=""
				class="absolute inset-0 w-full h-full object-cover opacity-30 pointer-events-none"
			/>
		{/if}
		<div class="absolute inset-0 bg-gradient-to-r from-[#090612] via-[#090612]/88 to-transparent pointer-events-none"></div>

		<div class="relative z-10 flex flex-col md:flex-row gap-8 sm:gap-10 items-start">
			<div class="w-48 sm:w-60 shrink-0 rounded-2xl overflow-hidden border border-purple-400/25 shadow-2xl bg-[#1a1033]">
				{#if item.poster_path}
					<img src={item.poster_path} alt={item.title} class="aspect-[2/3] w-full object-cover" />
				{:else}
					<div class="aspect-[2/3] flex flex-col items-center justify-center p-4 text-center gap-3">
						<KalendaLogo size={68} showWordmark={false} />
					</div>
				{/if}
			</div>

			<div class="flex-1 space-y-5 pt-2">
				<div class="flex flex-wrap items-center gap-2.5 text-sm text-purple-200/80 font-medium">
					{#if item.year > 0}
						<span>{item.year}</span>
						<span>·</span>
					{/if}
					<span>{formatDuration(item.duration_ms)}</span>
					{#if item.fsk_rating > 0}
						<span>·</span>
						<span class="px-2.5 py-0.5 rounded-lg text-xs font-bold bg-white/10 text-white border border-white/15">
							FSK {item.fsk_rating}
						</span>
					{/if}
				</div>

				<h1 class="text-3xl sm:text-5xl font-black tracking-tight text-white">{item.title}</h1>

				<p class="text-sm sm:text-base text-purple-100/85 leading-relaxed max-w-2xl">
					{item.overview || 'Keine Beschreibung hinterlegt.'}
				</p>

				<div class="flex flex-wrap items-center gap-3 pt-3">
					<a
						href={`/watch/${item.id}`}
						class="kalenda-btn-primary inline-flex items-center gap-2 px-7 py-3.5 rounded-2xl text-sm font-bold"
					>
						▶ {item.position_ms > 5000 && !item.is_watched ? 'Weiterschauen' : 'Jetzt abspielen'}
					</a>
					<button
						type="button"
						onclick={toggleWatched}
						class="px-5 py-3.5 rounded-2xl text-sm font-semibold bg-white/10 hover:bg-white/15 border border-white/15 text-white transition-colors"
					>
						{item.is_watched ? '✓ Gesehen' : 'Als gesehen markieren'}
					</button>
					{#if session.user?.role === 'admin'}
						<button
							type="button"
							onclick={() => rematchDialog?.open()}
							class="px-4 py-3.5 rounded-2xl text-sm font-medium bg-white/5 hover:bg-white/10 border border-white/10 text-purple-200 transition-colors"
						>
							Cover &amp; Infos anpassen
						</button>
					{/if}
				</div>
			</div>
		</div>
	</section>

	<RematchDialog bind:this={rematchDialog} {item} onUpdated={(u) => (item = u)} />
{/if}
