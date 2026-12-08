<script lang="ts">
	import { onDestroy, onMount } from 'svelte';
	import { goto } from '$app/navigation';
	import {
		apiClient,
		authHeaders,
		formatBitrate,
		formatBytes,
		type SessionInfo,
		type WebhookItem
	} from '$lib/api/client';
	import { session } from '$lib/stores/session.svelte';

	let sessions = $state<SessionInfo[]>([]);
	let shmDir = $state('/dev/shm/kalenda');
	let shmUsedBytes = $state(0);
	let memoryAllocMB = $state(0);
	let activeDirect = $state(0);
	let activeRemux = $state(0);
	let activeTranscode = $state(0);
	let webhooks = $state<WebhookItem[]>([]);

	let scanStatus = $state('');
	let scanRunning = $state(false);
	let scanProcessed = $state(0);
	let scanTotal = $state(0);
	let backupStatus = $state('');
	let enrichStatus = $state('');
	let tmdbConfigured = $state(false);
	let tmdbKeyInput = $state('');
	let hookName = $state('');
	let hookUrl = $state('');
	let pollTimer: ReturnType<typeof setInterval> | null = null;
	let scanPollTimer: ReturnType<typeof setInterval> | null = null;

	async function loadSessions() {
		const { data } = await apiClient.GET('/api/v1/admin/sessions', {
			params: { header: authHeaders(session.accessToken) }
		});
		if (!data) return;
		sessions = data.sessions ?? [];
		shmDir = data.shm_dir;
		shmUsedBytes = data.shm_used_bytes;
		memoryAllocMB = data.memory_alloc_mb;
		activeDirect = data.active_direct;
		activeRemux = data.active_remux;
		activeTranscode = data.active_transcode;
	}

	async function loadWebhooks() {
		const { data } = await apiClient.GET('/api/v1/admin/webhooks', {
			params: { header: authHeaders(session.accessToken) }
		});
		webhooks = data?.webhooks ?? [];
	}

	function applyScanProgress(data: {
		running: boolean;
		total_files: number;
		processed: number;
		scanned: number;
		skipped: number;
		errors: number;
		subtitles: number;
		current_file?: string;
	}) {
		scanRunning = data.running;
		scanProcessed = data.processed;
		scanTotal = data.total_files;

		if (data.running) {
			const progressText =
				data.total_files > 0 ? `${data.processed} / ${data.total_files} Dateien` : 'Durchsuche Ordner…';
			scanStatus = data.current_file
				? `Scan läuft (${progressText}) · ${data.current_file}`
				: `Scan läuft (${progressText})`;
			startScanPolling();
		} else {
			stopScanPolling();
			if (data.total_files > 0 || data.scanned > 0 || data.skipped > 0 || data.errors > 0) {
				const errPart = data.errors > 0 ? `, ${data.errors} übersprungen/fehlerhaft` : '';
				scanStatus = `Scan abgeschlossen: ${data.scanned} neu, ${data.skipped} unverändert, ${data.subtitles} Untertitel${errPart}.`;
			}
		}
	}

	async function pollScanStatus() {
		const { data } = await apiClient.GET('/api/v1/library/scan/status', {
			params: { header: authHeaders(session.accessToken) }
		});
		if (data) applyScanProgress(data);
	}

	function startScanPolling() {
		if (scanPollTimer) return;
		scanPollTimer = setInterval(pollScanStatus, 1500);
	}

	function stopScanPolling() {
		if (!scanPollTimer) return;
		clearInterval(scanPollTimer);
		scanPollTimer = null;
	}

	async function triggerScan() {
		if (scanRunning) return;
		scanRunning = true;
		scanStatus = 'Starte Medien-Scan im Hintergrund…';
		const { data, error } = await apiClient.POST('/api/v1/library/scan', {
			params: {
				header: authHeaders(session.accessToken),
				query: { async: true }
			}
		});
		if (error || !data) {
			scanRunning = false;
			scanStatus = 'Scan konnte nicht gestartet werden.';
			return;
		}
		applyScanProgress(data);
	}

	async function triggerBackup() {
		backupStatus = 'Erstelle SQLite WAL Online-Snapshot…';
		const { data, error } = await apiClient.POST('/api/v1/admin/backup', {
			params: { header: authHeaders(session.accessToken) }
		});
		if (error || !data) {
			backupStatus = 'Backup fehlgeschlagen.';
			return;
		}
		backupStatus = `Backup erstellt: ${data.backup_path}`;
	}

	async function killSession(id: string) {
		await apiClient.DELETE('/api/v1/admin/sessions/{session_id}', {
			params: { path: { session_id: id }, header: authHeaders(session.accessToken) }
		});
		await loadSessions();
	}

	async function addWebhook(e: SubmitEvent) {
		e.preventDefault();
		if (!hookName.trim() || !hookUrl.trim()) return;
		await apiClient.POST('/api/v1/admin/webhooks', {
			params: { header: authHeaders(session.accessToken) },
			body: {
				name: hookName.trim(),
				url: hookUrl.trim(),
				secret: '',
				events: 'playback.start,playback.pause,playback.stop'
			}
		});
		hookName = '';
		hookUrl = '';
		await loadWebhooks();
	}

	async function loadSettings() {
		const { data } = await apiClient.GET('/api/v1/admin/settings', {
			params: { header: authHeaders(session.accessToken) }
		});
		if (data) tmdbConfigured = data.tmdb_configured;
	}

	async function saveTMDBKey(e: SubmitEvent) {
		e.preventDefault();
		enrichStatus = 'Speichere TMDB API-Key & lade Cover…';
		const { data, error } = await apiClient.PUT('/api/v1/admin/settings', {
			params: { header: authHeaders(session.accessToken) },
			body: { tmdb_api_key: tmdbKeyInput.trim() }
		});
		if (error || !data) {
			enrichStatus = 'Speichern fehlgeschlagen.';
			return;
		}
		tmdbConfigured = data.tmdb_configured;
		tmdbKeyInput = '';
		enrichStatus = tmdbConfigured
			? 'TMDB API-Key in der Datenbank gespeichert – Cover & Metadaten werden aktualisiert.'
			: 'TMDB API-Key entfernt – automatischer Standard-Scraper aktiv.';
	}

	async function triggerEnrich() {
		enrichStatus = 'Lade fehlende Cover & Beschreibungen in die Datenbank…';
		const { data, error } = await apiClient.POST('/api/v1/library/enrich', {
			params: { header: authHeaders(session.accessToken) }
		});
		if (error || !data) {
			enrichStatus = 'Metadaten-Abruf fehlgeschlagen.';
			return;
		}
		enrichStatus = `Metadaten aktualisiert: ${data.enriched} angereichert, ${data.failed} fehlgeschlagen.`;
	}

	async function deleteWebhook(id: string) {
		await apiClient.DELETE('/api/v1/admin/webhooks/{id}', {
			params: { path: { id }, header: authHeaders(session.accessToken) }
		});
		await loadWebhooks();
	}

	onMount(async () => {
		session.init();
		if (!session.isAuthenticated || session.user?.role !== 'admin') {
			goto('/');
			return;
		}
		await Promise.all([loadSessions(), loadWebhooks(), loadSettings(), pollScanStatus()]);
		pollTimer = setInterval(loadSessions, 4000);
	});

	onDestroy(() => {
		if (pollTimer) clearInterval(pollTimer);
		stopScanPolling();
	});
</script>

<div class="space-y-8">
	<div class="flex flex-col sm:flex-row sm:items-center justify-between gap-4">
		<div>
			<h1 class="text-2xl sm:text-3xl font-black tracking-tight text-white">Admin & Live-Session-Monitor</h1>
			<p class="text-sm text-purple-200/70 mt-1">
				Direct-Play-First Telemetrie, GPU-Transcode-Überwachung, /dev/shm-Auslastung & Bibliothek-Steuerung.
			</p>
		</div>
		<div class="flex flex-wrap gap-2.5">
			<button
				type="button"
				onclick={triggerScan}
				disabled={scanRunning}
				class="kalenda-btn-primary px-4 py-2.5 rounded-xl text-xs font-bold disabled:opacity-50 disabled:cursor-not-allowed"
			>
				{scanRunning ? 'Scan läuft…' : 'Bibliothek scannen'}
			</button>
			<button
				type="button"
				onclick={triggerBackup}
				class="px-4 py-2.5 rounded-xl text-xs font-bold bg-white/10 hover:bg-white/15 border border-purple-400/25 text-white transition-colors"
			>
				SQLite Online-Backup
			</button>
		</div>
	</div>

	{#if scanStatus || backupStatus}
		<div class="kalenda-glass rounded-2xl p-4 text-xs text-purple-100 space-y-2 border-purple-400/35">
			{#if scanStatus}
				<div class="space-y-1.5">
					<p class="font-medium">{scanStatus}</p>
					{#if scanRunning}
						<div class="w-full h-1.5 rounded-full bg-white/10 overflow-hidden">
							<div
								class="h-full bg-gradient-to-r from-purple-500 to-fuchsia-400 transition-all duration-300"
								style="width: {scanTotal > 0 ? Math.max(8, Math.round((scanProcessed / scanTotal) * 100)) : 25}%"
							></div>
						</div>
					{/if}
				</div>
			{/if}
			{#if backupStatus}<p>{backupStatus}</p>{/if}
		</div>
	{/if}

	<!-- KPI Cards -->
	<div class="grid grid-cols-2 lg:grid-cols-4 gap-4">
		<div class="kalenda-glass rounded-2xl p-5 min-w-0">
			<p class="text-xs uppercase tracking-wider text-purple-300/70 truncate">Direct Play / Remux</p>
			<p class="text-3xl font-black text-emerald-400 mt-1">{activeDirect + activeRemux}</p>
		</div>
		<div class="kalenda-glass rounded-2xl p-5 min-w-0">
			<p class="text-xs uppercase tracking-wider text-purple-300/70 truncate">GPU Transcodes</p>
			<p class="text-3xl font-black text-purple-400 mt-1">{activeTranscode}</p>
		</div>
		<div class="kalenda-glass rounded-2xl p-5 min-w-0">
			<p class="text-xs uppercase tracking-wider text-purple-300/70 truncate" title={shmDir}>
				RAM-Disk ({shmDir.split('/').pop() || shmDir})
			</p>
			<p class="text-3xl font-black text-white mt-1">{formatBytes(shmUsedBytes)}</p>
		</div>
		<div class="kalenda-glass rounded-2xl p-5 min-w-0">
			<p class="text-xs uppercase tracking-wider text-purple-300/70 truncate">Go Server Heap</p>
			<p class="text-3xl font-black text-indigo-300 mt-1">{memoryAllocMB.toFixed(1)} MB</p>
		</div>
	</div>

	<!-- Active Sessions Table -->
	<section class="kalenda-glass rounded-3xl p-6 space-y-4">
		<div class="flex items-center justify-between">
			<h2 class="text-lg font-bold text-white">Aktive Streams ({sessions.length})</h2>
			<span class="text-xs text-purple-300/65">Auto-Refresh alle 4s</span>
		</div>

		{#if sessions.length === 0}
			<p class="text-sm text-purple-200/65 py-6 text-center">
				Aktuell keine laufenden Wiedergabe-Sessions. Server läuft im Idle-Modus ({memoryAllocMB.toFixed(1)} MB Heap).
			</p>
		{:else}
			<div class="overflow-x-auto">
				<table class="w-full text-left text-sm border-collapse">
					<thead>
						<tr class="border-b border-purple-500/20 text-xs uppercase tracking-wider text-purple-300/70">
							<th class="py-2.5 pr-4">Medium</th>
							<th class="py-2.5 pr-4">Nutzer / Client</th>
							<th class="py-2.5 pr-4">Modus</th>
							<th class="py-2.5 pr-4">Bitrate / FPS</th>
							<th class="py-2.5 pr-4">/dev/shm</th>
							<th class="py-2.5 text-right">Aktion</th>
						</tr>
					</thead>
					<tbody class="divide-y divide-white/5">
						{#each sessions as s (s.session_id)}
							<tr>
								<td class="py-3 pr-4 font-semibold text-white">{s.media_title}</td>
								<td class="py-3 pr-4 text-xs text-purple-200/80">
									{s.username} ({s.profile_name}) · {s.client}
								</td>
								<td class="py-3 pr-4">
									<span
										class="px-2.5 py-0.5 rounded-full text-[11px] font-bold {s.is_direct_play ? 'bg-emerald-500/20 text-emerald-300' : 'bg-purple-500/25 text-purple-200'}"
									>
										{s.mode}
									</span>
								</td>
								<td class="py-3 pr-4 font-mono text-xs text-purple-100">
									{formatBitrate(s.bitrate_bps)} · {s.fps.toFixed(0)} fps
								</td>
								<td class="py-3 pr-4 font-mono text-xs text-purple-200/75">
									{formatBytes(s.work_dir_bytes)}
								</td>
								<td class="py-3 text-right">
									<button
										type="button"
										onclick={() => killSession(s.session_id)}
										class="px-3 py-1.5 rounded-lg text-xs font-bold bg-rose-500/20 hover:bg-rose-500/35 text-rose-200 transition-colors"
									>
										Kill Session
									</button>
								</td>
							</tr>
						{/each}
					</tbody>
				</table>
			</div>
		{/if}
	</section>

	<!-- TMDB & Automatic Cover Enrichment -->
	<section class="kalenda-glass rounded-3xl p-6 space-y-4">
		<div class="flex flex-col sm:flex-row sm:items-center justify-between gap-3">
			<div>
				<h2 class="text-lg font-bold text-white">Cover &amp; Metadaten (TMDB)</h2>
				<p class="text-xs text-purple-200/70 mt-0.5">
					{#if tmdbConfigured}
						<span class="text-emerald-300 font-semibold">TMDB API-Key aktiv</span> — alle Film- &amp; Serien-Cover sowie deutsche Beschreibungen werden automatisch in SQLite und im lokalen WebP-Cache gespeichert.
					{:else}
						Automatische Cover-Erkennung ist aktiv. Hinterlege optional deinen kostenlosen TMDB API-Key für noch bessere deutsche Infos &amp; Backdrops.
					{/if}
				</p>
			</div>
			<button
				type="button"
				onclick={triggerEnrich}
				class="px-4 py-2 rounded-xl text-xs font-bold bg-white/10 hover:bg-white/15 border border-purple-400/25 text-white shrink-0"
			>
				Alle Cover jetzt laden
			</button>
		</div>

		<form onsubmit={saveTMDBKey} class="flex flex-col sm:flex-row gap-3">
			<input
				type="password"
				bind:value={tmdbKeyInput}
				placeholder={tmdbConfigured ? 'Neuen TMDB API-Key eingeben (überschreibt gespeicherten Key)…' : 'TMDB API-Key (v3) eingeben…'}
				class="flex-1 rounded-xl bg-black/40 border border-purple-500/30 px-3.5 py-2 text-sm text-white"
			/>
			<button type="submit" class="kalenda-btn-primary px-5 py-2 rounded-xl text-xs font-bold">
				TMDB-Key speichern
			</button>
		</form>

		{#if enrichStatus}
			<p class="text-xs text-purple-200">{enrichStatus}</p>
		{/if}
	</section>

	<!-- Smart-Home Webhooks -->
	<section class="kalenda-glass rounded-3xl p-6 space-y-4">
		<h2 class="text-lg font-bold text-white">Smart-Home Event-Webhooks</h2>
		<p class="text-xs text-purple-200/70">
			Sendet <code class="text-purple-300">playback.start</code>, <code class="text-purple-300">playback.pause</code> und <code class="text-purple-300">playback.stop</code> (z.B. für Home Assistant Kinolicht-Automationen).
		</p>

		<form onsubmit={addWebhook} class="flex flex-col sm:flex-row gap-3">
			<input
				type="text"
				bind:value={hookName}
				placeholder="Name (z.B. Home Assistant)"
				required
				class="rounded-xl bg-black/40 border border-purple-500/30 px-3.5 py-2 text-sm text-white sm:w-56"
			/>
			<input
				type="url"
				bind:value={hookUrl}
				placeholder="https://ha.local/api/webhook/kalenda"
				required
				class="flex-1 rounded-xl bg-black/40 border border-purple-500/30 px-3.5 py-2 text-sm text-white"
			/>
			<button type="submit" class="kalenda-btn-primary px-5 py-2 rounded-xl text-xs font-bold">
				Webhook hinzufügen
			</button>
		</form>

		{#if webhooks.length > 0}
			<ul class="divide-y divide-white/5 pt-2">
				{#each webhooks as hook (hook.id)}
					<li class="py-3 flex items-center justify-between gap-4 text-sm">
						<div>
							<p class="font-semibold text-white">{hook.name}</p>
							<p class="text-xs font-mono text-purple-300/70">{hook.url} · {hook.events}</p>
						</div>
						<button
							type="button"
							onclick={() => deleteWebhook(hook.id)}
							class="px-3 py-1.5 rounded-lg text-xs text-rose-300 bg-rose-500/10 hover:bg-rose-500/20"
						>
							Entfernen
						</button>
					</li>
				{/each}
			</ul>
		{/if}
	</section>
</div>
