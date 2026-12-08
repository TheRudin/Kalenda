import { apiClient, authHeaders, type Profile, type User } from '$lib/api/client';

const STORAGE_KEY = 'kalenda_session_v1';

interface PersistedSession {
	accessToken: string;
	refreshToken: string;
	user: User;
	profiles: Profile[];
	activeProfileId: string;
}

class SessionStore {
	accessToken = $state<string | null>(null);
	refreshToken = $state<string | null>(null);
	user = $state<User | null>(null);
	profiles = $state<Profile[]>([]);
	activeProfileId = $state<string>('');
	initialized = $state<boolean>(false);

	get isAuthenticated(): boolean {
		return Boolean(this.accessToken && this.user);
	}

	get activeProfile(): Profile | null {
		return this.profiles.find((p) => p.id === this.activeProfileId) ?? this.profiles[0] ?? null;
	}

	init() {
		if (this.initialized || typeof window === 'undefined') return;
		this.initialized = true;
		try {
			const raw = localStorage.getItem(STORAGE_KEY);
			if (!raw) return;
			const parsed: PersistedSession = JSON.parse(raw);
			this.accessToken = parsed.accessToken;
			this.refreshToken = parsed.refreshToken;
			this.user = parsed.user;
			this.profiles = parsed.profiles ?? [];
			this.activeProfileId = parsed.activeProfileId || this.profiles[0]?.id || '';
		} catch {
			this.clear();
		}
	}

	setAuth(accessToken: string, refreshToken: string, user: User, profiles: Profile[]) {
		this.accessToken = accessToken;
		this.refreshToken = refreshToken;
		this.user = user;
		this.profiles = profiles;
		if (!this.activeProfileId || !profiles.some((p) => p.id === this.activeProfileId)) {
			this.activeProfileId = profiles[0]?.id ?? '';
		}
		this.persist();
	}

	setProfiles(profiles: Profile[]) {
		this.profiles = profiles;
		if (!profiles.some((p) => p.id === this.activeProfileId)) {
			this.activeProfileId = profiles[0]?.id ?? '';
		}
		this.persist();
	}

	selectProfile(profileId: string) {
		this.activeProfileId = profileId;
		this.persist();
	}

	async tryRefresh(): Promise<boolean> {
		if (!this.refreshToken) return false;
		const { data, error } = await apiClient.POST('/api/v1/auth/refresh', {
			body: { refresh_token: this.refreshToken }
		});
		if (error || !data) {
			this.clear();
			return false;
		}
		this.setAuth(data.access_token, data.refresh_token, data.user, data.profiles ?? []);
		return true;
	}

	async syncMe(): Promise<boolean> {
		if (!this.accessToken) return false;
		const { data, error, response } = await apiClient.GET('/api/v1/auth/me', {
			params: { header: authHeaders(this.accessToken) }
		});
		if (response?.status === 401) {
			return this.tryRefresh();
		}
		if (error || !data) return false;
		this.user = data.user;
		this.setProfiles(data.profiles ?? []);
		return true;
	}

	clear() {
		this.accessToken = null;
		this.refreshToken = null;
		this.user = null;
		this.profiles = [];
		this.activeProfileId = '';
		if (typeof window !== 'undefined') {
			localStorage.removeItem(STORAGE_KEY);
		}
	}

	private persist() {
		if (typeof window === 'undefined' || !this.accessToken || !this.user) return;
		const payload: PersistedSession = {
			accessToken: this.accessToken,
			refreshToken: this.refreshToken ?? '',
			user: this.user,
			profiles: this.profiles,
			activeProfileId: this.activeProfileId
		};
		localStorage.setItem(STORAGE_KEY, JSON.stringify(payload));
	}
}

export const session = new SessionStore();
