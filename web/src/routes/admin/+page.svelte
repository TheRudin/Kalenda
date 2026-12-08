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
	let backupStatus = $state('');
	let hookName = $state('');
	let hookUrl = $state('');
	let pollTimer: ReturnType<typeof setInterval> | null = null;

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

	async function triggerScan() {
		scanStatus = 'Scanne Medien-Verzeichnisse mit ffprobe…';
		const { data, error } = await apiClient.POST('/api/v1/library/scan', {
			params: { header: authHeaders(session.accessToken) }
		});
		if (error || !data) {
			scanStatus = 'Scan fehlgeschlagen.';
			return;
		}
		scanStatus = `Scan abgeschlossen: ${data.scanned} neu, ${data.skipped} unverändert, ${data.subtitles} externe Untertitel.`;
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
		await Promise.all([loadSessions(), loadWebhooks()]);
		pollTimer = setInterval(loadSessions, 4000);
	});

	onDestroy(() => {
		if (pollTimer) clearInterval(pollTimer);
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
			<button type="button" onclick={triggerScan} class="kalenda-btn-primary px-4 py-2.5 rounded-xl text-xs font-bold">
				Bibliothek scannen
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
		<div class="kalenda-glass rounded-2xl p-4 text-xs text-purple-100 space-y-1 border-purple-400/35">
			{#if scanStatus}<p>{scanStatus}</p>{/if}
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
