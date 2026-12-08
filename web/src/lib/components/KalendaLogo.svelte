<script lang="ts">
	interface Props {
		size?: number;
		showWordmark?: boolean;
		subtitle?: string;
	}

	let { size = 40, showWordmark = true, subtitle = '' }: Props = $props();
</script>

<span class="inline-flex items-center gap-3 select-none group">
	<svg
		width={size}
		height={size}
		viewBox="0 0 128 128"
		fill="none"
		aria-hidden="true"
		class="shrink-0 transition-transform duration-300 group-hover:scale-105 drop-shadow-[0_0_16px_rgba(168,85,247,0.45)]"
	>
		<defs>
			<linearGradient id="kl-bg" x1="12" y1="8" x2="116" y2="120" gradientUnits="userSpaceOnUse">
				<stop offset="0%" stop-color="#22123A" />
				<stop offset="100%" stop-color="#0B0714" />
			</linearGradient>
			<linearGradient id="kl-violet" x1="22" y1="20" x2="108" y2="108" gradientUnits="userSpaceOnUse">
				<stop offset="0%" stop-color="#D8B4FE" />
				<stop offset="48%" stop-color="#9333EA" />
				<stop offset="100%" stop-color="#6366F1" />
			</linearGradient>
			<linearGradient id="kl-ear" x1="24" y1="30" x2="72" y2="96" gradientUnits="userSpaceOnUse">
				<stop offset="0%" stop-color="#F3E8FF" />
				<stop offset="100%" stop-color="#A855F7" />
			</linearGradient>
		</defs>
		<rect
			x="4"
			y="4"
			width="120"
			height="120"
			rx="28"
			fill="url(#kl-bg)"
			stroke="#A855F7"
			stroke-opacity="0.38"
			stroke-width="2"
		/>
		<path
			d="M40 34C56 26 78 28 89 40C99 51 102 66 96 79C91 90 80 96 70 96C62 96 58 91 58 85C58 79 63 75 69 75C73 75 76 77 77 80C82 78 85 71 84 63C82 51 73 43 60 43H44C34 43 26 51 26 62V86C26 91.5 30.5 96 36 96H45C49.5 96 53 92.5 53 88V72"
			stroke="url(#kl-violet)"
			stroke-width="9.5"
			stroke-linecap="round"
			stroke-linejoin="round"
		/>
		<path
			d="M27 57C27 42 39 32 54 33C64 34 71 42 71 53C71 65 62 74 49 74H40"
			fill="url(#kl-ear)"
			fill-opacity="0.2"
			stroke="url(#kl-ear)"
			stroke-width="4.5"
			stroke-linecap="round"
		/>
		<path d="M84 74C89 77 95 76 100 71" stroke="#F5D0FE" stroke-width="4.5" stroke-linecap="round" />
		<circle cx="74" cy="53" r="3.6" fill="#F5D0FE" />
	</svg>

	{#if showWordmark}
		<span class="flex flex-col leading-none">
			<span
				class="text-xl font-extrabold tracking-tight bg-gradient-to-r from-white via-purple-100 to-purple-400 bg-clip-text text-transparent"
			>
				Kalenda<span class="text-purple-400">.</span>
			</span>
			{#if subtitle}
				<span class="text-[10px] font-semibold uppercase tracking-[0.2em] text-purple-300/75 mt-1">
					{subtitle}
				</span>
			{/if}
		</span>
	{/if}
</span>
