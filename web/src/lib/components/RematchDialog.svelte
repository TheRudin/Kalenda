<script lang="ts">
	import { apiClient, authHeaders, type MediaItem } from '$lib/api/client';
	import { session } from '$lib/stores/session.svelte';

	interface Props {
		item: MediaItem;
		onUpdated: (updated: MediaItem) => void;
	}

	let { item, onUpdated }: Props = $props();

	let dialogEl: HTMLDialogElement | undefined = $state();
	let query = $state('');
	let tmdbId = $state('');
	let saving = $state(false);
	let errorMsg = $state('');

	export function open() {
		query = item.title;
		tmdbId = item.tmdb_id > 0 ? String(item.tmdb_id) : '';
		errorMsg = '';
		dialogEl?.showModal();
	}

	function handlePointerDismiss(e: PointerEvent) {
		if (!dialogEl || 'closedBy' in HTMLDialogElement.prototype) return;
		const r = dialogEl.getBoundingClientRect();
		const outside =
			e.clientX < r.left || e.clientX > r.right || e.clientY < r.top || e.clientY > r.bottom;
		if (outside) dialogEl.close();
	}

	async function submitRematch(e: SubmitEvent) {
		e.preventDefault();
		saving = true;
		errorMsg = '';
		const parsedId = tmdbId.trim() ? Number.parseInt(tmdbId.trim(), 10) : 0;
		const { data, error } = await apiClient.PUT('/api/v1/library/items/{id}/rematch', {
			params: {
				path: { id: item.id },
				header: authHeaders(session.accessToken)
			},
			body: {
				tmdb_id: Number.isFinite(parsedId) ? parsedId : 0,
				query: query.trim()
			}
		});
		saving = false;
		if (error || !data) {
			errorMsg = 'Re-Matching fehlgeschlagen. Prüfe TMDB-ID oder API-Key.';
			return;
		}
		onUpdated(data);
		dialogEl?.close();
	}
</script>

<dialog
	bind:this={dialogEl}
	closedby="any"
	aria-labelledby="rematch-dialog-title"
	onpointerup={handlePointerDismiss}
>
	<div class="p-6">
		<div class="flex items-start justify-between gap-4 mb-5">
			<div>
				<h1 id="rematch-dialog-title" class="text-lg font-bold text-white">
					Manuelles TMDB Re-Matching
				</h1>
				<p class="text-xs text-purple-200/70 mt-1">
					Korrigiere Metadaten, FSK-Freigabe & lokalen WebP-Cover-Cache.
				</p>
			</div>
			<form method="dialog">
				<button
					type="submit"
					aria-label="Schliessen"
					class="p-1.5 rounded-lg text-purple-200/70 hover:text-white hover:bg-white/10 transition-colors"
				>
					✕
				</button>
			</form>
		</div>

		<form onsubmit={submitRematch} class="space-y-4">
			<div>
				<label for="rematch-query" class="block text-xs font-semibold uppercase tracking-wider text-purple-200/80 mb-1.5">
					Titel / Suchbegriff
				</label>
				<!-- svelte-ignore a11y_autofocus -->
				<input
					id="rematch-query"
					type="text"
					bind:value={query}
					autofocus
					required
					class="w-full rounded-xl bg-black/40 border border-purple-500/30 px-3.5 py-2.5 text-sm text-white focus:border-purple-400 focus:outline-none"
					placeholder="z.B. Dune: Part Two"
				/>
			</div>

			<div>
				<label for="rematch-tmdb" class="block text-xs font-semibold uppercase tracking-wider text-purple-200/80 mb-1.5">
					TMDB ID (optional, exakt)
				</label>
				<input
					id="rematch-tmdb"
					type="number"
					bind:value={tmdbId}
					min="0"
					class="w-full rounded-xl bg-black/40 border border-purple-500/30 px-3.5 py-2.5 text-sm text-white focus:border-purple-400 focus:outline-none"
					placeholder="z.B. 693134"
				/>
			</div>

			{#if errorMsg}
				<p class="text-xs text-rose-400 bg-rose-950/50 border border-rose-500/30 rounded-lg px-3 py-2">
					{errorMsg}
				</p>
			{/if}

			<div class="flex justify-end gap-2.5 pt-2">
				<button
					type="button"
					onclick={() => dialogEl?.close()}
					class="px-4 py-2 rounded-xl text-sm font-medium text-purple-200 hover:bg-white/10 transition-colors"
				>
					Abbrechen
				</button>
				<button
					type="submit"
					disabled={saving}
					class="kalenda-btn-primary px-5 py-2 rounded-xl text-sm font-semibold disabled:opacity-50"
				>
					{saving ? 'Synchronisiere…' : 'TMDB übernehmen'}
				</button>
			</div>
		</form>
	</div>
</dialog>
