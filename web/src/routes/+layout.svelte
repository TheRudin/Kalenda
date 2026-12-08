<script lang="ts">
	import '../app.css';
	import { onMount } from 'svelte';
	import { page } from '$app/stores';
	import { goto } from '$app/navigation';
	import KalendaLogo from '$lib/components/KalendaLogo.svelte';
	import { session } from '$lib/stores/session.svelte';

	let { children } = $props();

	onMount(async () => {
		session.init();
		if (session.isAuthenticated) {
			const ok = await session.syncMe();
			if (!ok && $page.url.pathname !== '/login') {
				session.clear();
				goto('/login');
			}
		} else if ($page.url.pathname !== '/login') {
			goto('/login');
		}
	});

	function logout() {
		session.clear();
		goto('/login');
	}
</script>

<div class="min-h-dvh flex flex-col">
	{#if $page.url.pathname !== '/login'}
		<header class="sticky top-0 z-40 kalenda-glass border-b border-purple-500/15">
			<nav aria-label="Hauptnavigation" class="max-w-7xl mx-auto px-4 sm:px-6 h-16 flex items-center justify-between gap-4">
				<a href="/" class="focus-visible:outline-2 focus-visible:outline-purple-400 rounded-xl">
					<KalendaLogo size={38} showWordmark={true} />
				</a>

				{#if session.isAuthenticated}
					<div class="flex items-center gap-1 sm:gap-2">
						<a
							href="/"
							class="px-3.5 py-2 rounded-xl text-sm font-medium transition-colors {$page.url.pathname === '/' ? 'bg-purple-500/20 text-white border border-purple-400/30' : 'text-purple-200/75 hover:text-white hover:bg-white/5'}"
						>
							Bibliothek
						</a>
						<a
							href="/profiles"
							class="px-3.5 py-2 rounded-xl text-sm font-medium transition-colors {$page.url.pathname.startsWith('/profiles') ? 'bg-purple-500/20 text-white border border-purple-400/30' : 'text-purple-200/75 hover:text-white hover:bg-white/5'}"
						>
							Profile
						</a>
						{#if session.user?.role === 'admin'}
							<a
								href="/admin"
								class="px-3.5 py-2 rounded-xl text-sm font-medium transition-colors {$page.url.pathname.startsWith('/admin') ? 'bg-purple-500/20 text-white border border-purple-400/30' : 'text-purple-200/75 hover:text-white hover:bg-white/5'}"
							>
								Admin
							</a>
						{/if}
					</div>

					<div class="flex items-center gap-3">
						{#if session.activeProfile}
							<a
								href="/profiles"
								class="hidden sm:inline-flex items-center gap-2 px-3 py-1.5 rounded-full bg-white/5 border border-purple-400/20 hover:border-purple-400/45 transition-colors"
							>
								<span
									class="w-5 h-5 rounded-full text-[10px] font-bold flex items-center justify-center text-white"
									style={`background-color: ${session.activeProfile.avatar_color || '#9333EA'}`}
								>
									{session.activeProfile.name.slice(0, 1).toUpperCase()}
								</span>
								<span class="text-xs font-medium text-purple-100">{session.activeProfile.name}</span>
								<span class="text-[10px] px-1.5 py-0.5 rounded bg-purple-500/20 text-purple-200">
									FSK {session.activeProfile.max_fsk}
								</span>
							</a>
						{/if}
						<button
							type="button"
							onclick={logout}
							class="px-3 py-1.5 rounded-xl text-xs font-medium text-purple-200/75 hover:text-white hover:bg-white/10 transition-colors"
						>
							Abmelden
						</button>
					</div>
				{/if}
			</nav>
		</header>
	{/if}

	<main class="flex-1 w-full max-w-7xl mx-auto px-4 sm:px-6 py-6">
		{@render children()}
	</main>
</div>
