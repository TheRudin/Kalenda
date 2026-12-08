<script lang="ts">
	import { onMount } from 'svelte';
	import { page } from '$app/stores';
	import { goto } from '$app/navigation';
	import {
		apiClient,
		authHeaders,
		formatDuration,
		type SeasonGroup,
		type SeriesDetail
	} from '$lib/api/client';
	import { session } from '$lib/stores/session.svelte';
	import KalendaLogo from '$lib/components/KalendaLogo.svelte';

	let series = $state<SeriesDetail | null>(null);
	let selectedSeason = $state<number>(1);
	let loading = $state(true);
	let errorMsg = $state('');

	let seriesId = $derived($page.params.id ?? '');
	let activeSeason: SeasonGroup | undefined = $derived(
		series?.seasons?.find((s) => s.season_number === selectedSeason) ?? series?.seasons?.[0]
	);

	function cleanEpisodeLabel(title: string, epNum: number): string {
		const parts = title.split('–');
		if (parts.length > 1) return parts.slice(1).join('–').trim();
		return title || `Episode ${epNum}`;
	}

	onMount(async () => {
		session.init();
		if (!session.isAuthenticated) {
			goto('/login');
			return;
		}
		loading = true;
		const { data, error, response } = await apiClient.GET('/api/v1/library/series/{id}', {
			params: {
				path: { id: seriesId },
				header: authHeaders(session.accessToken),
				query: { profile_id: session.activeProfile?.id || undefined }
			}
		});
		loading = false;
		if (response?.status === 403) {
			errorMsg = 'Diese Serie überschreitet das FSK-Limit des aktiven Profils.';
			return;
		}
		if (error || !data) {
			errorMsg = 'Serie nicht gefunden.';
			return;
		}
		series = data;
		if (data.seasons && data.seasons.length > 0) {
			selectedSeason = data.seasons[0].season_number;
		}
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
{:else if series}
	<div class="space-y-8">
		<!-- Series Hero Backdrop -->
		<section class="relative overflow-hidden rounded-3xl border border-purple-500/20 bg-[#120c22] p-6 sm:p-12 shadow-2xl">
			{#if series.backdrop_path || series.poster_path}
				<img
					src={series.backdrop_path || series.poster_path}
					alt=""
					class="absolute inset-0 w-full h-full object-cover opacity-30 pointer-events-none"
				/>
			{/if}
			<div class="absolute inset-0 bg-gradient-to-r from-[#090612] via-[#090612]/88 to-transparent pointer-events-none"></div>

			<div class="relative z-10 flex flex-col md:flex-row gap-8 sm:gap-10 items-start">
				<div class="w-44 sm:w-56 shrink-0 rounded-2xl overflow-hidden border border-purple-400/25 shadow-2xl bg-[#1a1033]">
					{#if series.poster_path}
						<img src={series.poster_path} alt={series.title} class="aspect-[2/3] w-full object-cover" />
					{:else}
						<div class="aspect-[2/3] flex items-center justify-center">
							<KalendaLogo size={64} showWordmark={false} />
						</div>
					{/if}
				</div>

				<div class="flex-1 space-y-4 pt-1">
					<div class="flex flex-wrap items-center gap-2.5 text-sm text-purple-200/80 font-medium">
						{#if series.year > 0}
							<span>{series.year}</span>
							<span>·</span>
						{/if}
						<span>{series.season_count} {series.season_count === 1 ? 'Staffel' : 'Staffeln'}</span>
						<span>·</span>
						<span>{series.episode_count} {series.episode_count === 1 ? 'Folge' : 'Folgen'}</span>
						{#if series.fsk_rating > 0}
							<span>·</span>
							<span class="px-2.5 py-0.5 rounded-lg text-xs font-bold bg-white/10 text-white border border-white/15">
								FSK {series.fsk_rating}
							</span>
						{/if}
					</div>

					<h1 class="text-3xl sm:text-5xl font-black tracking-tight text-white">{series.title}</h1>

					{#if series.overview}
						<p class="text-sm sm:text-base text-purple-100/85 leading-relaxed max-w-2xl">
							{series.overview}
						</p>
					{/if}

					{#if series.next_episode_id}
						<div class="pt-3">
							<a
								href={`/watch/${series.next_episode_id}`}
								class="kalenda-btn-primary inline-flex items-center gap-2 px-7 py-3.5 rounded-2xl text-sm font-bold"
							>
								▶ Jetzt abspielen
							</a>
						</div>
					{/if}
				</div>
			</div>
		</section>

		<!-- Season Selector Tabs -->
		{#if series.seasons && series.seasons.length > 0}
			<section class="space-y-5">
				<div class="flex flex-wrap items-center gap-2">
					{#each series.seasons as season (season.season_number)}
						<button
							type="button"
							onclick={() => (selectedSeason = season.season_number)}
							class="px-4 py-2 rounded-xl text-sm font-semibold transition-all {selectedSeason === season.season_number ? 'bg-purple-600 text-white shadow-[0_0_18px_rgba(147,51,234,0.45)]' : 'bg-white/5 text-purple-200/75 hover:bg-white/10 hover:text-white border border-purple-500/15'}"
						>
							{season.season_number === 0 ? 'Specials' : `Staffel ${season.season_number}`}
						</button>
					{/each}
				</div>

				<!-- Ordered Episode List for Selected Season -->
				<div class="grid gap-3.5">
					{#each activeSeason?.episodes ?? [] as ep (ep.id)}
						{@const progressPct =
							ep.duration_ms > 0 && ep.position_ms > 0
								? Math.min(100, Math.round((ep.position_ms / ep.duration_ms) * 100))
								: 0}
						<article
							class="kalenda-glass rounded-2xl overflow-hidden border border-purple-500/15 hover:border-purple-400/45 transition-all group"
						>
							<a href={`/watch/${ep.id}`} class="flex flex-col sm:flex-row gap-4 p-3.5 sm:p-4 items-start sm:items-center">
								<div class="relative w-full sm:w-52 aspect-video shrink-0 rounded-xl overflow-hidden bg-[#17102a]">
									{#if ep.backdrop_path || ep.poster_path}
										<img
											src={ep.backdrop_path || ep.poster_path}
											alt={ep.title}
											loading="lazy"
											class="w-full h-full object-cover group-hover:scale-105 transition-transform duration-300"
										/>
									{:else}
										<div class="w-full h-full flex items-center justify-center">
											<KalendaLogo size={38} showWordmark={false} />
										</div>
									{/if}
									<div
										class="absolute inset-0 bg-black/30 opacity-0 group-hover:opacity-100 transition-opacity flex items-center justify-center"
									>
										<span class="w-11 h-11 rounded-full bg-purple-600/90 text-white flex items-center justify-center text-sm shadow-lg">
											▶
										</span>
									</div>
									{#if progressPct > 0}
										<div class="absolute bottom-0 inset-x-0 h-1 bg-white/20">
											<div class="h-full bg-purple-400" style={`width: ${progressPct}%`}></div>
										</div>
									{/if}
								</div>

								<div class="flex-1 min-w-0 space-y-1.5">
									<div class="flex items-center justify-between gap-3">
										<h3 class="text-base font-bold text-white group-hover:text-purple-300 transition-colors truncate">
											<span class="text-purple-400 mr-2">E{String(ep.episode_number).padStart(2, '0')}</span>
											{cleanEpisodeLabel(ep.title, ep.episode_number)}
										</h3>
										<div class="flex items-center gap-2 shrink-0 text-xs text-purple-200/75">
											{#if ep.is_watched}
												<span class="px-2 py-0.5 rounded-md bg-emerald-500/20 text-emerald-300 font-semibold">✓ Gesehen</span>
											{/if}
											<span>{formatDuration(ep.duration_ms)}</span>
										</div>
									</div>
									{#if ep.overview}
										<p class="text-xs sm:text-sm text-purple-200/75 line-clamp-2 leading-relaxed">
											{ep.overview}
										</p>
									{/if}
								</div>
							</a>
						</article>
					{/each}
				</div>
			</section>
		{/if}
	</div>
{/if}
