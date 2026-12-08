<script lang="ts">
	import {
		formatDuration,
		primaryAudioStream,
		primaryVideoStream,
		resolutionBadge,
		type MediaItem
	} from '$lib/api/client';

	interface Props {
		item: MediaItem;
	}

	let { item }: Props = $props();

	let video = $derived(primaryVideoStream(item));
	let audio = $derived(primaryAudioStream(item));
	let res = $derived(resolutionBadge(item.height));
	let progressPct = $derived(
		item.duration_ms > 0 && item.position_ms > 0
			? Math.min(100, Math.round((item.position_ms / item.duration_ms) * 100))
			: 0
	);
</script>

<article class="media-card group">
	{#if item.poster_path}
		<img
			src={item.poster_path}
			alt={item.title}
			loading="lazy"
			class="aspect-[2/3] w-full object-cover bg-[#130d24]"
		/>
	{:else}
		<div
			class="media aspect-[2/3] w-full relative flex flex-col items-center justify-center p-5 text-center overflow-hidden bg-gradient-to-br from-[#231242] via-[#130c26] to-[#0b0714]"
		>
			<div
				class="absolute -top-12 -right-12 w-36 h-36 rounded-full bg-purple-600/20 blur-2xl pointer-events-none"
			></div>
			<svg width="52" height="52" viewBox="0 0 128 128" fill="none" aria-hidden="true" class="opacity-45 mb-3">
				<path
					d="M40 34C56 26 78 28 89 40C99 51 102 66 96 79C91 90 80 96 70 96C62 96 58 91 58 85C58 79 63 75 69 75C73 75 76 77 77 80C82 78 85 71 84 63C82 51 73 43 60 43H44C34 43 26 51 26 62V86C26 91.5 30.5 96 36 96H45C49.5 96 53 92.5 53 88V72"
					stroke="#C084FC"
					stroke-width="9"
					stroke-linecap="round"
					stroke-linejoin="round"
				/>
				<circle cx="74" cy="53" r="3.6" fill="#F5D0FE" />
			</svg>
			<span class="text-xs font-semibold uppercase tracking-[0.2em] text-purple-300/65">
				{item.type === 'episode' ? `S${String(item.season_number).padStart(2, '0')}E${String(item.episode_number).padStart(2, '0')}` : 'Kalenda Cinema'}
			</span>
		</div>
	{/if}

	<!-- Technical HDR/4K Badges Overlay -->
	<div class="absolute top-2.5 left-2.5 flex flex-wrap gap-1.5 pointer-events-none">
		{#if res}
			<span class="px-2 py-0.5 rounded-md text-[10px] font-bold tracking-wider bg-black/75 text-white border border-white/15 backdrop-blur-md">
				{res}
			</span>
		{/if}
		{#if video && video.hdr_format && video.hdr_format !== 'SDR'}
			<span class="px-2 py-0.5 rounded-md text-[10px] font-bold tracking-wider bg-purple-600/85 text-white border border-purple-300/35 backdrop-blur-md">
				{video.hdr_format.replace('_', ' ')}
			</span>
		{/if}
	</div>

	{#if item.fsk_rating > 0}
		<span
			class="absolute top-2.5 right-2.5 px-1.5 py-0.5 rounded-md text-[10px] font-bold bg-black/70 text-purple-200 border border-purple-400/25 pointer-events-none"
		>
			FSK {item.fsk_rating}
		</span>
	{/if}

	{#if progressPct > 0}
		<div class="w-full h-1 bg-white/10">
			<div class="h-full bg-gradient-to-r from-purple-400 to-indigo-400" style={`width: ${progressPct}%`}></div>
		</div>
	{/if}

	<header class="p-3.5 flex flex-col gap-1">
		<h3 class="text-sm font-semibold text-white truncate">
			<a href={`/item/${item.id}`} class="card-link hover:text-purple-300 transition-colors">
				{item.title}
			</a>
		</h3>
		<p class="text-xs text-purple-200/65 flex items-center gap-2 truncate">
			{#if item.year > 0}
				<span>{item.year}</span>
				<span>·</span>
			{/if}
			<span>{formatDuration(item.duration_ms)}</span>
			{#if audio?.codec}
				<span>·</span>
				<span class="uppercase">{audio.codec}</span>
			{/if}
		</p>
	</header>
</article>
