<script lang="ts">
	import { onMount } from 'svelte';
	import { goto } from '$app/navigation';
	import { apiClient, authHeaders, type Profile } from '$lib/api/client';
	import { session } from '$lib/stores/session.svelte';

	let profiles = $state<Profile[]>([]);
	let name = $state('');
	let maxFsk = $state(18);
	let prefAudio = $state('ger');
	let prefSub = $state('ger');
	let forceSub = $state(true);
	let avatarColor = $state('#9333EA');
	let saving = $state(false);

	const palette = ['#9333EA', '#6366F1', '#EC4899', '#10B981', '#F59E0B', '#06B6D4'];

	async function loadProfiles() {
		const { data } = await apiClient.GET('/api/v1/profiles', {
			params: { header: authHeaders(session.accessToken) }
		});
		profiles = data?.profiles ?? [];
		session.setProfiles(profiles);
	}

	async function createProfile(e: SubmitEvent) {
		e.preventDefault();
		if (!name.trim()) return;
		saving = true;
		const { data } = await apiClient.POST('/api/v1/profiles', {
			params: { header: authHeaders(session.accessToken) },
			body: {
				name: name.trim(),
				avatar_color: avatarColor,
				max_fsk: maxFsk,
				pref_audio_lang: prefAudio,
				pref_sub_lang: prefSub,
				force_sub_enabled: forceSub
			}
		});
		saving = false;
		if (data) {
			name = '';
			await loadProfiles();
		}
	}

	async function deleteProfile(id: string) {
		await apiClient.DELETE('/api/v1/profiles/{id}', {
			params: { path: { id }, header: authHeaders(session.accessToken) }
		});
		await loadProfiles();
	}

	onMount(async () => {
		session.init();
		if (!session.isAuthenticated) {
			goto('/login');
			return;
		}
		await loadProfiles();
	});
</script>

<div class="space-y-8">
	<div>
		<h1 class="text-2xl sm:text-3xl font-black tracking-tight text-white">Profile & Jugendschutz</h1>
		<p class="text-sm text-purple-200/70 mt-1">
			Wähle dein aktives Profil für FSK-Filter, Weiterschauen-Fortschritt und automatische Sprach-/Forced-Sub-Auswahl.
		</p>
	</div>

	<div class="grid sm:grid-cols-2 lg:grid-cols-3 gap-4">
		{#each profiles as p (p.id)}
			{@const isActive = session.activeProfile?.id === p.id}
			<article
				class="kalenda-glass rounded-2xl p-5 flex flex-col justify-between gap-4 border {isActive ? 'border-purple-400 shadow-[0_0_24px_rgba(168,85,247,0.28)]' : 'border-purple-500/15'}"
			>
				<div class="flex items-center gap-3.5">
					<div
						class="w-12 h-12 rounded-2xl flex items-center justify-center text-lg font-black text-white shadow-lg"
						style={`background-color: ${p.avatar_color || '#9333EA'}`}
					>
						{p.name.slice(0, 1).toUpperCase()}
					</div>
					<div>
						<h2 class="font-bold text-white">{p.name}</h2>
						<p class="text-xs text-purple-200/70">
							FSK ≤ {p.max_fsk} · Audio: {p.pref_audio_lang.toUpperCase()} · Sub: {p.pref_sub_lang.toUpperCase()}
							{p.force_sub_enabled ? ' (Forced)' : ''}
						</p>
					</div>
				</div>

				<div class="flex items-center gap-2">
					<button
						type="button"
						onclick={() => {
							session.selectProfile(p.id);
							goto('/');
						}}
						class="flex-1 py-2 rounded-xl text-xs font-bold transition-colors {isActive ? 'bg-purple-600 text-white' : 'bg-white/10 hover:bg-purple-600/70 text-white'}"
					>
						{isActive ? 'Aktives Profil' : 'Profil wählen'}
					</button>
					{#if profiles.length > 1}
						<button
							type="button"
							onclick={() => deleteProfile(p.id)}
							class="px-3 py-2 rounded-xl text-xs font-semibold text-rose-300 bg-rose-500/10 hover:bg-rose-500/20"
						>
							Löschen
						</button>
					{/if}
				</div>
			</article>
		{/each}
	</div>

	<section class="kalenda-glass rounded-3xl p-6 max-w-4xl space-y-5">
		<h2 class="text-lg font-bold text-white">Neues Profil erstellen</h2>
		<form onsubmit={createProfile} class="grid sm:grid-cols-2 gap-4">
			<div class="sm:col-span-2">
				<label for="prof-name" class="block text-xs font-semibold uppercase tracking-wider text-purple-200/80 mb-1.5">
					Profilname
				</label>
				<input
					id="prof-name"
					type="text"
					bind:value={name}
					required
					placeholder="z.B. Wohnzimmer, Kinder"
					class="w-full rounded-xl bg-black/40 border border-purple-500/30 px-3.5 py-2.5 text-sm text-white focus:border-purple-400 focus:outline-none"
				/>
			</div>

			<div>
				<label for="prof-fsk" class="block text-xs font-semibold uppercase tracking-wider text-purple-200/80 mb-1.5">
					Maximale FSK-Freigabe
				</label>
				<select
					id="prof-fsk"
					bind:value={maxFsk}
					class="w-full rounded-xl bg-black/50 border border-purple-500/30 px-3.5 py-2.5 text-sm text-white"
				>
					<option value={0}>FSK 0</option>
					<option value={6}>FSK 6</option>
					<option value={12}>FSK 12</option>
					<option value={16}>FSK 16</option>
					<option value={18}>FSK 18 (Unbegrenzt)</option>
				</select>
			</div>

			<div>
				<span class="block text-xs font-semibold uppercase tracking-wider text-purple-200/80 mb-1.5">
					Avatar-Farbe
				</span>
				<div class="flex items-center gap-2 pt-1">
					{#each palette as color}
						<button
							type="button"
							aria-label={`Farbe ${color}`}
							onclick={() => (avatarColor = color)}
							class="w-7 h-7 rounded-full transition-transform {avatarColor === color ? 'scale-115 ring-2 ring-white' : ''}"
							style={`background-color: ${color}`}
						></button>
					{/each}
				</div>
			</div>

			<div>
				<label for="prof-audio" class="block text-xs font-semibold uppercase tracking-wider text-purple-200/80 mb-1.5">
					Bevorzugte Tonspur
				</label>
				<select
					id="prof-audio"
					bind:value={prefAudio}
					class="w-full rounded-xl bg-black/50 border border-purple-500/30 px-3.5 py-2.5 text-sm text-white"
				>
					<option value="ger">Deutsch (ger)</option>
					<option value="eng">English (eng)</option>
					<option value="fra">Français (fra)</option>
				</select>
			</div>

			<div>
				<label for="prof-sub" class="block text-xs font-semibold uppercase tracking-wider text-purple-200/80 mb-1.5">
					Bevorzugte Untertitel
				</label>
				<select
					id="prof-sub"
					bind:value={prefSub}
					class="w-full rounded-xl bg-black/50 border border-purple-500/30 px-3.5 py-2.5 text-sm text-white"
				>
					<option value="ger">Deutsch (ger)</option>
					<option value="eng">English (eng)</option>
					<option value="fra">Français (fra)</option>
				</select>
			</div>

			<label class="sm:col-span-2 inline-flex items-center gap-2.5 text-sm text-purple-100 cursor-pointer">
				<input type="checkbox" bind:checked={forceSub} class="w-4 h-4 rounded" />
				Forced Subtitles automatisch aktivieren (z.B. für fremdsprachige Szenen)
			</label>

			<div class="sm:col-span-2 pt-1">
				<button type="submit" disabled={saving} class="kalenda-btn-primary px-6 py-2.5 rounded-xl text-sm font-bold">
					{saving ? 'Erstelle…' : 'Profil anlegen'}
				</button>
			</div>
		</form>
	</section>
</div>
