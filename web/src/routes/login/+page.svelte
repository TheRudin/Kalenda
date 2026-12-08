<script lang="ts">
	import { goto } from '$app/navigation';
	import { apiClient } from '$lib/api/client';
	import { session } from '$lib/stores/session.svelte';
	import KalendaLogo from '$lib/components/KalendaLogo.svelte';

	let username = $state('');
	let password = $state('');
	let loading = $state(false);
	let errorMsg = $state('');

	async function handleLogin(e: SubmitEvent) {
		e.preventDefault();
		if (loading) return;
		loading = true;
		errorMsg = '';
		const { data, error } = await apiClient.POST('/api/v1/auth/login', {
			body: { username, password }
		});
		loading = false;
		if (error || !data) {
			errorMsg = 'Benutzername oder Passwort ungültig.';
			return;
		}
		session.setAuth(data.access_token, data.refresh_token, data.user, data.profiles ?? []);
		goto('/');
	}
</script>

<div class="min-h-[85dvh] flex items-center justify-center px-4">
	<div class="w-full max-w-md kalenda-glass rounded-3xl p-8 sm:p-10 shadow-2xl border-purple-500/25 space-y-8 relative overflow-hidden">
		<div class="absolute -top-24 -right-24 w-56 h-56 rounded-full bg-purple-600/20 blur-3xl pointer-events-none"></div>

		<div class="flex flex-col items-center text-center space-y-3 relative z-10">
			<KalendaLogo size={72} showWordmark={true} subtitle="4K HDR Direct-Play" />
			<p class="text-sm text-purple-200/70 pt-1">
				Melde dich bei deinem Kalenda-Medienserver an.
			</p>
		</div>

		<form onsubmit={handleLogin} class="space-y-4 relative z-10">
			<div>
				<label for="login-username" class="block text-xs font-semibold uppercase tracking-wider text-purple-200/80 mb-1.5">
					Benutzername
				</label>
				<input
					id="login-username"
					type="text"
					autocomplete="username"
					placeholder="admin"
					bind:value={username}
					required
					class="w-full rounded-2xl bg-black/45 border border-purple-500/30 px-4 py-3 text-sm text-white focus:border-purple-400 focus:outline-none"
				/>
			</div>

			<div>
				<label for="login-password" class="block text-xs font-semibold uppercase tracking-wider text-purple-200/80 mb-1.5">
					Passwort
				</label>
				<input
					id="login-password"
					type="password"
					autocomplete="current-password"
					bind:value={password}
					required
					class="w-full rounded-2xl bg-black/45 border border-purple-500/30 px-4 py-3 text-sm text-white focus:border-purple-400 focus:outline-none"
				/>
			</div>

			{#if errorMsg}
				<p role="alert" class="text-xs text-rose-300 bg-rose-950/60 border border-rose-500/35 rounded-xl px-3.5 py-2.5">
					{errorMsg}
				</p>
			{/if}

			<button
				type="submit"
				disabled={loading}
				class="w-full kalenda-btn-primary py-3 rounded-2xl text-sm font-bold tracking-wide disabled:opacity-50"
			>
				{loading ? 'Anmelden…' : 'Anmelden'}
			</button>
		</form>
	</div>
</div>
