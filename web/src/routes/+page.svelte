<script lang="ts">
	import { onMount } from 'svelte';
	import { goto } from '$app/navigation';
	import {
		apiClient,
		authHeaders,
		formatDuration,
		primaryVideoStream,
		resolutionBadge,
		type MediaItem
	} from '$lib/api/client';
	import { session } from '$lib/stores/session.svelte';
	import KalendaLogo from '$lib/components/KalendaLogo.svelte';
	import MediaCard from '$lib/components/MediaCard.svelte';

	let items = $state<MediaItem[]>([]);
	let continueWatching = $state<MediaItem[]>([]);
	let search = $state('');
	let typeFilter = $state<'' | 'movie' | 'episode'>('');
	let loading = $state(true);

	let hero = $derived(continueWatching[0] ?? items[0] ?? null);
	let heroVideo = $derived(hero ? primaryVideoStream(hero) : undefined);

	async function loadLibrary(includeContinueWatching = false) {
		if (!session.isAuthenticated) return;
		loading = true;
		const profileId = session.activeProfile?.id ?? '';

		const libPromise = apiClient.GET('/api/v1/library/items', {
			params: {
				header: authHeaders(session.accessToken),
				query: {
					profile_id: profileId || undefined,
					type: typeFilter || undefined,
					q: search.trim() || undefined,
					limit: 60
				}
			}
		});

		if (includeContinueWatching && profileId) {
			const [libRes, cwRes] = await Promise.all([
				libPromise,
				apiClient.GET('/api/v1/library/continue-watching', {
					params: {
						header: authHeaders(session.accessToken),
						query: { profile_id: profileId, limit: 12 }
					}
				})
			]);
			items = libRes.data?.items ?? [];
			continueWatching = cwRes.data?.items ?? [];
		} else {
			const libRes = await libPromise;
			items = libRes.data?.items ?? [];
		}
		loading = false;
	}

	onMount(async () => {
		session.init();
		if (!session.isAuthenticated) {
			goto('/login');
			return;
		}
		await loadLibrary(true);
	});

	let searchTimeout: ReturnType<typeof setTimeout> | null = null;
	function onSearchInput() {
		if (searchTimeout) clearTimeout(searchTimeout);
		searchTimeout = setTimeout(() => {
			loadLibrary();
		}, 180);
	}
</script>

<div class="space-y-10">
	<!-- Cinematic Hero Spotlight -->
	{#if hero}
		<section
			class="relative overflow-hidden rounded-3xl border border-purple-500/25 bg-gradient-to-br from-[#231144] via-[#120b24] to-[#080510] p-6 sm:p-10 shadow-2xl"
		>
			{#if hero.backdrop_path}
				<img
					src={hero.backdrop_path}
					alt=""
					class="absolute inset-0 w-full h-full object-cover opacity-30 mix-blend-luminosity pointer-events-none"
				/>
			{/if}
			<div
				class="absolute inset-0 bg-gradient-to-r from-[#090612] via-[#090612]/80 to-transparent pointer-events-none"
			></div>

			<div class="relative z-10 max-w-2xl space-y-4">
				<div class="flex flex-wrap items-center gap-2">
					<span class="px-2.5 py-1 rounded-full text-[11px] font-bold uppercase tracking-widest bg-purple-500/25 text-purple-200 border border-purple-400/35">
						Direct-Play Ready
					</span>
					{#if resolutionBadge(hero.height)}
						<span class="px-2.5 py-1 rounded-full text-[11px] font-bold bg-white/10 text-white">
							{resolutionBadge(hero.height)}
						</span>
					{/if}
					{#if heroVideo?.hdr_format && heroVideo.hdr_format !== 'SDR'}
						<span class="px-2.5 py-1 rounded-full text-[11px] font-bold bg-fuchsia-600/30 text-fuchsia-200 border border-fuchsia-400/30">
							{heroVideo.hdr_format.replace('_', ' ')}
						</span>
					{/if}
					{#if hero.year > 0}
						<span class="text-xs text-purple-200/75 font-medium">{hero.year}</span>
					{/if}
					<span class="text-xs text-purple-200/75 font-medium">{formatDuration(hero.duration_ms)}</span>
				</div>

				<h1 class="text-3xl sm:text-5xl font-black tracking-tight text-white">
					{hero.title}
				</h1>

				<p class="text-sm sm:text-base text-purple-100/75 leading-relaxed line-clamp-3">
					{hero.overview ||
						`${resolutionBadge(hero.height) || 'HD'} ${heroVideo?.codec?.toUpperCase() || ''} ${heroVideo?.hdr_format && heroVideo.hdr_format !== 'SDR' ? heroVideo.hdr_format : ''} · Bereit für Direct Play im Heimnetz oder adaptives HLS-Streaming.`.trim()}
				</p>

				<div class="flex flex-wrap items-center gap-3 pt-2">
					<a
						href={`/watch/${hero.id}`}
						class="kalenda-btn-primary inline-flex items-center gap-2 px-6 py-3 rounded-2xl text-sm font-bold"
					>
						▶ {hero.position_ms > 0 ? 'Weiterschauen' : 'Jetzt abspielen'}
					</a>
					<a
						href={`/item/${hero.id}`}
						class="inline-flex items-center gap-2 px-5 py-3 rounded-2xl text-sm font-semibold bg-white/10 hover:bg-white/15 border border-white/15 text-white transition-colors"
					>
						Details & Spuren
					</a>
				</div>
			</div>
		</section>
	{/if}

	<!-- Continue Watching Rail -->
	{#if continueWatching.length > 0}
		<section class="space-y-4">
			<div class="flex items-center justify-between">
				<h2 class="text-lg font-bold tracking-tight text-white flex items-center gap-2">
					<span class="w-2 h-2 rounded-full bg-purple-400"></span>
					Weiterschauen
				</h2>
			</div>
			<div class="grid grid-cols-2 sm:grid-cols-3 md:grid-cols-4 lg:grid-cols-6 gap-4">
				{#each continueWatching as item (item.id)}
					<MediaCard {item} />
				{/each}
			</div>
		</section>
	{/if}

	<!-- Filter & Search Toolbar -->
	<section class="space-y-5">
		<div class="flex flex-col sm:flex-row sm:items-center justify-between gap-4">
			<div class="flex items-center gap-2">
				{#each [
					{ id: '', label: 'Alle Medien' },
					{ id: 'movie', label: 'Filme' },
					{ id: 'episode', label: 'Serien' }
				] as tab}
					<button
						type="button"
						onclick={() => {
							typeFilter = tab.id as '' | 'movie' | 'episode';
							loadLibrary();
						}}
						class="px-4 py-2 rounded-xl text-sm font-semibold transition-all {typeFilter === tab.id ? 'bg-purple-600 text-white shadow-[0_0_20px_rgba(147,51,234,0.45)]' : 'bg-white/5 text-purple-200/75 hover:bg-white/10 hover:text-white border border-purple-500/15'}"
					>
						{tab.label}
					</button>
				{/each}
			</div>

			<div class="relative w-full sm:w-80">
				<label for="library-search" class="sr-only">Mediathek durchsuchen</label>
				<input
					id="library-search"
					type="search"
					bind:value={search}
					oninput={onSearchInput}
					placeholder="Filme oder Serien suchen…"
					class="w-full rounded-2xl bg-[#110c21] border border-purple-500/25 px-4 py-2.5 text-sm text-white placeholder:text-purple-300/45 focus:border-purple-400 focus:outline-none"
				/>
			</div>
		</div>

		{#if loading}
			<div class="grid grid-cols-2 sm:grid-cols-3 md:grid-cols-4 lg:grid-cols-6 gap-4">
				{#each Array(6) as _}
					<div class="aspect-[2/3] rounded-2xl bg-purple-950/30 border border-purple-500/10 animate-pulse"></div>
				{/each}
			</div>
		{:else if items.length === 0}
			<div class="kalenda-glass rounded-3xl p-12 text-center space-y-4 flex flex-col items-center">
				<KalendaLogo size={56} showWordmark={false} />
				<h2 class="text-lg font-bold text-white">Noch keine Medien gefunden</h2>
				<p class="text-sm text-purple-200/70 max-w-md mx-auto">
					Lege 4K-MKV- oder MP4-Dateien in dein Medien-Verzeichnis und starte einen Scan im Admin-Dashboard.
				</p>
				{#if session.user?.role === 'admin'}
					<a href="/admin" class="inline-block kalenda-btn-primary px-5 py-2.5 rounded-xl text-sm font-bold">
						Zum Admin-Dashboard
					</a>
				{/if}
			</div>
		{:else}
			<div class="grid grid-cols-2 sm:grid-cols-3 md:grid-cols-4 lg:grid-cols-6 gap-4">
				{#each items as item (item.id)}
					<MediaCard {item} />
				{/each}
			</div>
		{/if}
	</section>
</div>
