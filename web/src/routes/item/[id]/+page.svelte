<script lang="ts">
	import { onMount } from 'svelte';
	import { page } from '$app/stores';
	import { goto } from '$app/navigation';
	import {
		apiClient,
		authHeaders,
		formatBitrate,
		formatBytes,
		formatDuration,
		resolutionBadge,
		type MediaItem
	} from '$lib/api/client';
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
			errorMsg = 'Medium nicht gefunden.';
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
	<div class="h-80 rounded-3xl bg-purple-950/30 border border-purple-500/15 animate-pulse"></div>
{:else if errorMsg}
	<div class="kalenda-glass rounded-3xl p-10 text-center space-y-4">
		<p class="text-rose-300 font-semibold">{errorMsg}</p>
		<a href="/" class="inline-block kalenda-btn-primary px-5 py-2.5 rounded-xl text-sm font-bold">
			Zurück zur Bibliothek
		</a>
	</div>
{:else if item}
	<div class="space-y-8">
		<!-- Backdrop Hero Header -->
		<section class="relative overflow-hidden rounded-3xl border border-purple-500/25 bg-[#120c22] p-6 sm:p-10 shadow-2xl">
			{#if item.backdrop_path}
				<img src={item.backdrop_path} alt="" class="absolute inset-0 w-full h-full object-cover opacity-25 pointer-events-none" />
			{/if}
			<div class="absolute inset-0 bg-gradient-to-r from-[#090612] via-[#090612]/85 to-transparent pointer-events-none"></div>

			<div class="relative z-10 flex flex-col md:flex-row gap-8 items-start">
				<div class="w-44 sm:w-52 shrink-0 rounded-2xl overflow-hidden border border-purple-400/25 shadow-2xl bg-[#1a1033]">
					{#if item.poster_path}
						<img src={item.poster_path} alt={item.title} class="aspect-[2/3] w-full object-cover" />
					{:else}
						<div class="aspect-[2/3] flex flex-col items-center justify-center p-4 text-center gap-3">
							<KalendaLogo size={64} showWordmark={false} />
							<span class="text-xs uppercase tracking-widest text-purple-300/75 font-semibold">{item.container}</span>
						</div>
					{/if}
				</div>

				<div class="flex-1 space-y-5">
					<div class="flex flex-wrap items-center gap-2">
						{#if resolutionBadge(item.height)}
							<span class="px-2.5 py-1 rounded-lg text-xs font-bold bg-purple-600/80 text-white">
								{resolutionBadge(item.height)}
							</span>
						{/if}
						<span class="px-2.5 py-1 rounded-lg text-xs font-semibold bg-white/10 text-purple-100 uppercase">
							{item.container}
						</span>
						{#if item.fsk_rating > 0}
							<span class="px-2.5 py-1 rounded-lg text-xs font-semibold bg-white/10 text-purple-100">
								FSK {item.fsk_rating}
							</span>
						{/if}
						{#if item.year > 0}
							<span class="text-sm text-purple-200/75">{item.year}</span>
						{/if}
						<span class="text-sm text-purple-200/75">{formatDuration(item.duration_ms)}</span>
						<span class="text-sm text-purple-200/75">{formatBitrate(item.bitrate_bps)}</span>
						<span class="text-sm text-purple-200/75">{formatBytes(item.file_size)}</span>
					</div>

					<h1 class="text-3xl sm:text-4xl font-black tracking-tight text-white">{item.title}</h1>
					<p class="text-sm sm:text-base text-purple-100/80 leading-relaxed max-w-3xl">
						{item.overview || 'Keine TMDB-Beschreibung vorhanden. Admins können das Medium jederzeit manuell neu zuordnen.'}
					</p>

					<div class="flex flex-wrap items-center gap-3 pt-2">
						<a
							href={`/watch/${item.id}`}
							class="kalenda-btn-primary inline-flex items-center gap-2 px-6 py-3 rounded-2xl text-sm font-bold"
						>
							▶ {item.position_ms > 5000 && !item.is_watched ? 'Weiterschauen' : 'Abspielen'}
						</a>
						<button
							type="button"
							onclick={toggleWatched}
							class="px-4 py-3 rounded-2xl text-sm font-semibold bg-white/10 hover:bg-white/15 border border-white/15 text-white transition-colors"
						>
							{item.is_watched ? '✓ Gesehen' : 'Als gesehen markieren'}
						</button>
						{#if session.user?.role === 'admin'}
							<button
								type="button"
								onclick={() => rematchDialog?.open()}
								class="px-4 py-3 rounded-2xl text-sm font-semibold bg-purple-500/15 hover:bg-purple-500/25 border border-purple-400/35 text-purple-100 transition-colors"
							>
								TMDB Re-Match
							</button>
						{/if}
					</div>
				</div>
			</div>
		</section>

		<!-- Media Streams Technical Matrix -->
		<section class="kalenda-glass rounded-3xl p-6 space-y-4">
			<h2 class="text-base font-bold text-white">Streams & Spuren (ffprobe Analyse)</h2>
			<div class="overflow-x-auto">
				<table class="w-full text-left text-sm border-collapse">
					<thead>
						<tr class="border-b border-purple-500/20 text-xs uppercase tracking-wider text-purple-300/70">
							<th class="py-2.5 pr-4">Typ</th>
							<th class="py-2.5 pr-4">Codec</th>
							<th class="py-2.5 pr-4">Sprache</th>
							<th class="py-2.5 pr-4">Format / Kanäle</th>
							<th class="py-2.5">Flags</th>
						</tr>
					</thead>
					<tbody class="divide-y divide-white/5">
						{#each item.streams ?? [] as st (st.id)}
							<tr class="text-purple-100/90">
								<td class="py-3 pr-4 capitalize font-medium text-white">{st.stream_type}</td>
								<td class="py-3 pr-4 uppercase font-mono text-xs text-purple-300">{st.codec}</td>
								<td class="py-3 pr-4 uppercase text-xs">{st.language}</td>
								<td class="py-3 pr-4 text-xs">
									{#if st.stream_type === 'video'}
										{st.bit_depth}-Bit · {st.hdr_format}
									{:else if st.stream_type === 'audio'}
										{st.channels} ch
									{:else}
										{st.external_path ? 'Extern (.srt/.ass)' : 'Eingebettet'}
									{/if}
								</td>
								<td class="py-3 text-xs space-x-1.5">
									{#if st.is_default}
										<span class="px-2 py-0.5 rounded bg-white/10 text-white">Default</span>
									{/if}
									{#if st.is_forced}
										<span class="px-2 py-0.5 rounded bg-purple-500/30 text-purple-200">Forced</span>
									{/if}
								</td>
							</tr>
						{/each}
					</tbody>
				</table>
			</div>
		</section>
	</div>

	<RematchDialog bind:this={rematchDialog} {item} onUpdated={(u) => (item = u)} />
{/if}
