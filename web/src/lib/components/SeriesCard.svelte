<script lang="ts">
	import type { SeriesItem } from '$lib/api/client';
	import KalendaLogo from '$lib/components/KalendaLogo.svelte';

	interface Props {
		series: SeriesItem;
	}

	let { series }: Props = $props();

	let seasonText = $derived(
		series.season_count === 1 ? '1 Staffel' : `${series.season_count} Staffeln`
	);
	let episodeText = $derived(
		series.episode_count === 1 ? '1 Folge' : `${series.episode_count} Folgen`
	);
</script>

<article class="media-card group">
	{#if series.poster_path}
		<img
			src={series.poster_path}
			alt={series.title}
			loading="lazy"
			class="aspect-[2/3] w-full object-cover bg-[#130d24]"
		/>
	{:else}
		<div
			class="media aspect-[2/3] w-full relative flex flex-col items-center justify-center p-5 text-center overflow-hidden bg-gradient-to-br from-[#231242] via-[#130c26] to-[#0b0714] gap-3"
		>
			<KalendaLogo size={52} showWordmark={false} />
			<span class="text-xs font-semibold uppercase tracking-[0.2em] text-purple-300/65">Serie</span>
		</div>
	{/if}

	{#if series.fsk_rating > 0}
		<span
			class="absolute top-2.5 right-2.5 px-2 py-0.5 rounded-md text-[10px] font-bold bg-black/70 text-purple-100 border border-white/15 backdrop-blur-md pointer-events-none"
		>
			FSK {series.fsk_rating}
		</span>
	{/if}

	<header class="p-3.5 flex flex-col gap-1">
		<h3 class="text-sm font-semibold text-white truncate">
			<a href={`/series/${series.id}`} class="card-link hover:text-purple-300 transition-colors">
				{series.title}
			</a>
		</h3>
		<p class="text-xs text-purple-200/65 flex items-center gap-1.5 truncate">
			{#if series.year > 0}
				<span>{series.year}</span>
				<span>·</span>
			{/if}
			<span>{seasonText} · {episodeText}</span>
		</p>
	</header>
</article>
