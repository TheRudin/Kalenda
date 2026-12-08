import createClient from 'openapi-fetch';
import type { paths, components } from './schema';

export type MediaItem = components['schemas']['MediaItemDTO'];
export type MediaStream = components['schemas']['MediaStreamDTO'];
export type SeriesItem = components['schemas']['SeriesDTO'];
export type SeriesDetail = components['schemas']['SeriesDetailDTO'];
export type SeasonGroup = components['schemas']['SeasonDTO'];
export type Profile = components['schemas']['ProfileDTO'];
export type User = components['schemas']['UserDTO'];
export type SessionInfo = components['schemas']['SessionInfo'];
export type DecisionResult = components['schemas']['Result'];
export type WebhookItem = components['schemas']['WebhookDTO'];

export const apiClient = createClient<paths>({
	baseUrl: ''
});

export function authHeaders(token: string | null): { Authorization: string } {
	return {
		Authorization: token ? `Bearer ${token}` : ''
	};
}

export function formatBitrate(bps?: number): string {
	if (!bps || bps <= 0) return '—';
	if (bps >= 1_000_000) return `${(bps / 1_000_000).toFixed(1)} Mbit/s`;
	return `${Math.round(bps / 1_000)} kbit/s`;
}

export function formatBytes(bytes?: number): string {
	if (!bytes || bytes <= 0) return '0 B';
	const units = ['B', 'KB', 'MB', 'GB', 'TB'];
	let v = bytes;
	let i = 0;
	while (v >= 1024 && i < units.length - 1) {
		v /= 1024;
		i++;
	}
	return `${v.toFixed(i === 0 ? 0 : 1)} ${units[i]}`;
}

export function formatDuration(ms?: number): string {
	if (!ms || ms <= 0) return '—';
	const totalSec = Math.floor(ms / 1000);
	if (totalSec < 60) return `0:${String(totalSec).padStart(2, '0')}`;
	const h = Math.floor(totalSec / 3600);
	const m = Math.floor((totalSec % 3600) / 60);
	if (h > 0) return `${h}h ${m}m`;
	return `${m}m`;
}

export function resolutionBadge(height?: number): string {
	if (!height) return '';
	if (height >= 2000) return '4K UHD';
	if (height >= 1000) return '1080p';
	if (height >= 700) return '720p';
	return `${height}p`;
}

export function primaryVideoStream(item: MediaItem): MediaStream | undefined {
	return item.streams?.find((s) => s.stream_type === 'video');
}

export function primaryAudioStream(item: MediaItem): MediaStream | undefined {
	return item.streams?.find((s) => s.stream_type === 'audio');
}
