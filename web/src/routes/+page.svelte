<script lang="ts">
	import { onMount } from 'svelte';
	import { goto } from '$app/navigation';
	import {
		apiClient,
		authHeaders,
		formatDuration,
		type MediaItem,
		type SeriesItem
	} from '$lib/api/client';
	import { session } from '$lib/stores/session.svelte';
	import KalendaLogo from '$lib/components/KalendaLogo.svelte';
	import MediaCard from '$lib/components/MediaCard.svelte';
	import SeriesCard from '$lib/components/SeriesCard.svelte';

	let movies = $state<MediaItem[]>([]);
	let seriesList = $state<SeriesItem[]>([]);
	let continueWatching = $state<MediaItem[]>([]);
	let search = $state('');
	let filterTab = $state<'all' | 'movies' | 'series'>('all');
	let loading = $state(true);

	let heroMovie = $derived(continueWatching[0] ?? movies[0] ?? null);
	let heroSeries = $derived(!heroMovie ? seriesList[0] ?? null : null);

	async function loadLibrary(includeContinueWatching = false) {
		if (!session.isAuthenticated) return;
		loading = true;
		const profileId = session.activeProfile?.id ?? '';
		const q = search.trim() || undefined;

		const [moviesRes, seriesRes, cwRes] = await Promise.all([
			filterTab !== 'series'
				? apiClient.GET('/api/v1/library/items', {
						params: {
							header: authHeaders(session.accessToken),
							query: {
								profile_id: profileId || undefined,
								type: 'movie',
								q,
								limit: 60
							}
						}
					})
				: Promise.resolve({ data: null }),
			filterTab !== 'movies'
				? apiClient.GET('/api/v1/library/series', {
						params: {
							header: authHeaders(session.accessToken),
							query: {
								profile_id: profileId || undefined,
								q,
								limit: 60
							}
						}
					})
				: Promise.resolve({ data: null }),
			includeContinueWatching && profileId
				? apiClient.GET('/api/v1/library/continue-watching', {
						params: {
							header: authHeaders(session.accessToken),
							query: { profile_id: profileId, limit: 12 }
						}
					})
				: Promise.resolve({ data: null })
		]);

		if (moviesRes.data) movies = moviesRes.data.items ?? [];
		if (seriesRes.data) seriesList = seriesRes.data.series ?? [];
		if (cwRes.data) continueWatching = cwRes.data.items ?? [];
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
			loadLibrary(false);
		}, 180);
	}
</script>

<div class="space-y-10">
	<!-- Cinematic Hero Spotlight -->
	{#if heroMovie}
		<section
			class="relative overflow-hidden rounded-3xl border border-purple-500/20 bg-gradient-to-br from-[#231144] via-[#120b24] to-[#080510] p-6 sm:p-10 min-h-[20rem] flex items-end shadow-2xl"
		>
			{#if heroMovie.backdrop_path || heroMovie.poster_path}
				<img
					src={heroMovie.backdrop_path || heroMovie.poster_path}
					alt=""
					class="absolute inset-0 w-full h-full object-cover opacity-40 pointer-events-none"
				/>
			{/if}
			<div
				class="absolute inset-0 bg-gradient-to-r from-[#080510] via-[#080510]/85 to-transparent pointer-events-none"
			></div>
			<div
				class="absolute inset-0 bg-gradient-to-t from-[#080510] via-transparent to-transparent pointer-events-none"
			></div>

			<div class="relative z-10 max-w-2xl space-y-4">
				<div class="flex flex-wrap items-center gap-2.5 text-xs font-semibold text-purple-200/85">
					{#if heroMovie.year > 0}
						<span>{heroMovie.year}</span>
						<span>·</span>
					{/if}
					<span>{formatDuration(heroMovie.duration_ms)}</span>
					{#if heroMovie.fsk_rating > 0}
						<span>·</span>
						<span class="px-2 py-0.5 rounded-md bg-white/10 text-white border border-white/15">
							FSK {heroMovie.fsk_rating}
						</span>
					{/if}
				</div>

				<h1 class="text-3xl sm:text-5xl font-black tracking-tight text-white">
					{heroMovie.title}
				</h1>

				{#if heroMovie.overview}
					<p class="text-sm sm:text-base text-purple-100/80 leading-relaxed line-clamp-3">
						{heroMovie.overview}
					</p>
				{/if}

				<div class="flex flex-wrap items-center gap-3 pt-2">
					<a
						href={`/watch/${heroMovie.id}`}
						class="kalenda-btn-primary inline-flex items-center gap-2 px-6 py-3 rounded-2xl text-sm font-bold"
					>
						▶ {heroMovie.position_ms > 5000 && !heroMovie.is_watched ? 'Weiterschauen' : 'Jetzt abspielen'}
					</a>
					<a
						href={heroMovie.type === 'episode' && heroMovie.series_id
							? `/series/${heroMovie.series_id}`
							: `/item/${heroMovie.id}`}
						class="inline-flex items-center gap-2 px-5 py-3 rounded-2xl text-sm font-semibold bg-white/10 hover:bg-white/15 border border-white/15 text-white transition-colors"
					>
						Mehr Infos
					</a>
				</div>
			</div>
		</section>
	{:else if heroSeries}
		<section
			class="relative overflow-hidden rounded-3xl border border-purple-500/20 bg-gradient-to-br from-[#231144] via-[#120b24] to-[#080510] p-6 sm:p-10 min-h-[20rem] flex items-end shadow-2xl"
		>
			{#if heroSeries.backdrop_path || heroSeries.poster_path}
				<img
					src={heroSeries.backdrop_path || heroSeries.poster_path}
					alt=""
					class="absolute inset-0 w-full h-full object-cover opacity-40 pointer-events-none"
				/>
			{/if}
			<div class="absolute inset-0 bg-gradient-to-r from-[#080510] via-[#080510]/85 to-transparent pointer-events-none"></div>
			<div class="relative z-10 max-w-2xl space-y-4">
				<div class="flex items-center gap-2.5 text-xs font-semibold text-purple-200/85">
					{#if heroSeries.year > 0}
						<span>{heroSeries.year}</span>
						<span>·</span>
					{/if}
					<span>{heroSeries.season_count} {heroSeries.season_count === 1 ? 'Staffel' : 'Staffeln'}</span>
					{#if heroSeries.fsk_rating > 0}
						<span>·</span>
						<span class="px-2 py-0.5 rounded-md bg-white/10 text-white border border-white/15">
							FSK {heroSeries.fsk_rating}
						</span>
					{/if}
				</div>
				<h1 class="text-3xl sm:text-5xl font-black tracking-tight text-white">{heroSeries.title}</h1>
				{#if heroSeries.overview}
					<p class="text-sm sm:text-base text-purple-100/80 leading-relaxed line-clamp-3">{heroSeries.overview}</p>
				{/if}
				<div class="pt-2">
					<a href={`/series/${heroSeries.id}`} class="kalenda-btn-primary inline-flex items-center gap-2 px-6 py-3 rounded-2xl text-sm font-bold">
						Staffeln &amp; Episoden ansehen
					</a>
				</div>
			</div>
		</section>
	{/if}

	<!-- Continue Watching Rail -->
	{#if continueWatching.length > 0 && !search.trim()}
		<section class="space-y-4">
			<h2 class="text-lg font-bold tracking-tight text-white flex items-center gap-2">
				<span class="w-2 h-2 rounded-full bg-purple-400"></span>
				Weiterschauen
			</h2>
			<div class="grid grid-cols-2 sm:grid-cols-3 md:grid-cols-4 lg:grid-cols-6 gap-4">
				{#each continueWatching as item (item.id)}
					<MediaCard {item} />
				{/each}
			</div>
		</section>
	{/if}

	<!-- Filter & Search Toolbar -->
	<section class="space-y-8">
		<div class="flex flex-col sm:flex-row sm:items-center justify-between gap-4">
			<div class="flex items-center gap-2">
				{#each [
					{ id: 'all', label: 'Alle' },
					{ id: 'movies', label: 'Filme' },
					{ id: 'series', label: 'Serien' }
				] as tab}
					<button
						type="button"
						onclick={() => {
							filterTab = tab.id as 'all' | 'movies' | 'series';
							loadLibrary(false);
						}}
						class="px-4 py-2 rounded-xl text-sm font-semibold transition-all {filterTab === tab.id ? 'bg-purple-600 text-white shadow-[0_0_20px_rgba(147,51,234,0.45)]' : 'bg-white/5 text-purple-200/75 hover:bg-white/10 hover:text-white border border-purple-500/15'}"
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
		{:else if (filterTab === 'movies' && movies.length === 0) || (filterTab === 'series' && seriesList.length === 0) || (filterTab === 'all' && movies.length === 0 && seriesList.length === 0)}
			<div class="kalenda-glass rounded-3xl p-12 text-center space-y-4 flex flex-col items-center">
				<KalendaLogo size={56} showWordmark={false} />
				<h2 class="text-lg font-bold text-white">Noch keine Titel vorhanden</h2>
				<p class="text-sm text-purple-200/70 max-w-md mx-auto">
					Füge Filme oder Serien zu deiner Bibliothek hinzu und starte einen Scan im Admin-Bereich.
				</p>
				{#if session.user?.role === 'admin'}
					<a href="/admin" class="inline-block kalenda-btn-primary px-5 py-2.5 rounded-xl text-sm font-bold">
						Zum Admin-Bereich
					</a>
				{/if}
			</div>
		{:else}
			{#if filterTab !== 'series' && movies.length > 0}
				<div class="space-y-4">
					<h2 class="text-lg font-bold tracking-tight text-white flex items-center gap-2">
						<span class="w-2 h-2 rounded-full bg-purple-400"></span>
						Filme
					</h2>
					<div class="grid grid-cols-2 sm:grid-cols-3 md:grid-cols-4 lg:grid-cols-6 gap-4">
						{#each movies as item (item.id)}
							<MediaCard {item} />
						{/each}
					</div>
				</div>
			{/if}

			{#if filterTab !== 'movies' && seriesList.length > 0}
				<div class="space-y-4">
					<h2 class="text-lg font-bold tracking-tight text-white flex items-center gap-2">
						<span class="w-2 h-2 rounded-full bg-indigo-400"></span>
						Serien
					</h2>
					<div class="grid grid-cols-2 sm:grid-cols-3 md:grid-cols-4 lg:grid-cols-6 gap-4">
						{#each seriesList as series (series.id)}
							<SeriesCard {series} />
						{/each}
					</div>
				</div>
			{/if}
		{/if}
	</section>
</div>
