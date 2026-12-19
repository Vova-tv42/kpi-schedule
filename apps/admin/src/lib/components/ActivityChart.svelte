<script lang="ts">
	interface ActionItem {
		id: string;
		action_type: string;
		action_name: string;
		status_code: number;
		duration_ms: number;
		created_at: string;
	}

	interface Props {
		actions: ActionItem[];
		loading?: boolean;
		retentionHours?: number;
	}

	let { actions, loading = false, retentionHours = 72 }: Props = $props();

	interface Bucket {
		key: number;
		start: number;
		end: number;
		label: string;
		rangeLabel: string;
		count: number;
		errors: number;
		avgMs: number;
	}

	const CATEGORY_LABELS: Record<string, string> = {
		telegram_command: 'Commands',
		telegram_callback: 'Callbacks',
		telegram_message: 'Messages',
		extension_sync: 'Syncs',
		cron_alert: 'Alerts',
		admin_action: 'Admin'
	};

	const BUCKET_COUNT = 24;
	const CHART_W = 720;
	const CHART_H = 196;
	const PAD_TOP = 16;
	const PAD_RIGHT = 40;
	const PAD_BOTTOM = 28;
	const PAD_LEFT = 4;
	const PLOT_W = CHART_W - PAD_LEFT - PAD_RIGHT;
	const PLOT_H = CHART_H - PAD_TOP - PAD_BOTTOM;

	let hoveredIndex = $state<number | null>(null);

	function formatHour(ms: number) {
		const d = new Date(ms);
		return d.toLocaleTimeString([], { hour: '2-digit', minute: '2-digit', hour12: false });
	}

	function formatDayHour(ms: number) {
		const d = new Date(ms);
		return `${d.toLocaleDateString([], { month: 'short', day: 'numeric' })} ${formatHour(ms)}`;
	}

	const chartData = $derived.by(() => {
		const hourMs = 3_600_000;
		const now = Date.now();
		const timestamps = actions
			.map((a) => Date.parse(a.created_at))
			.filter((t) => Number.isFinite(t));

		if (timestamps.length === 0) {
			return { buckets: [] as Bucket[], maxCount: 4, peakIndex: -1, yTicks: [0, 2, 4] };
		}

		const oldest = Math.min(...timestamps);
		const newest = Math.max(...timestamps, now);
		const rawSpan = Math.max(newest - oldest, hourMs);
		const bucketSize = rawSpan <= 24 * hourMs ? hourMs : Math.ceil(rawSpan / (BUCKET_COUNT * hourMs)) * hourMs;
		const endTime = Math.ceil(newest / bucketSize) * bucketSize;
		const startTime = endTime - BUCKET_COUNT * bucketSize;

		const buckets: Bucket[] = Array.from({ length: BUCKET_COUNT }, (_, i) => {
			const start = startTime + i * bucketSize;
			const end = start + bucketSize;
			return {
				key: start,
				start,
				end,
				label: bucketSize <= hourMs ? formatHour(start) : new Date(start).toLocaleDateString([], { month: 'short', day: 'numeric' }),
				rangeLabel:
					bucketSize <= hourMs
						? `${formatHour(start)}–${formatHour(end)}`
						: `${formatDayHour(start)}–${formatDayHour(end)}`,
				count: 0,
				errors: 0,
				avgMs: 0
			};
		});

		const durationSums = new Array<number>(BUCKET_COUNT).fill(0);

		for (const act of actions) {
			const t = Date.parse(act.created_at);
			if (!Number.isFinite(t)) continue;
			const idx = Math.min(BUCKET_COUNT - 1, Math.max(0, Math.floor((t - startTime) / bucketSize)));
			buckets[idx].count += 1;
			if (act.status_code >= 400) buckets[idx].errors += 1;
			durationSums[idx] += Number(act.duration_ms) || 0;
		}

		let peakIndex = -1;
		let peakCount = 0;
		for (let i = 0; i < buckets.length; i++) {
			if (buckets[i].count > 0) {
				buckets[i].avgMs = Math.round(durationSums[i] / buckets[i].count);
			}
			if (buckets[i].count > peakCount) {
				peakCount = buckets[i].count;
				peakIndex = i;
			}
		}

		const rawMax = Math.max(peakCount, 4);
		const step = rawMax <= 8 ? Math.ceil(rawMax / 2) : Math.ceil(rawMax / 4 / 5) * 5;
		const yMax = step * (rawMax <= 8 ? 2 : 4);
		const yTicks = rawMax <= 8 ? [0, step, yMax] : [0, step * 2, yMax];

		return { buckets, maxCount: yMax, peakIndex, yTicks };
	});

	const categoryBreakdown = $derived.by(() => {
		const counts = new Map<string, number>();
		for (const act of actions) {
			const key = act.action_type || 'other';
			counts.set(key, (counts.get(key) ?? 0) + 1);
		}
		const total = actions.length || 1;
		return [...counts.entries()]
			.sort((a, b) => b[1] - a[1])
			.slice(0, 5)
			.map(([type, count]) => ({
				type,
				label: CATEGORY_LABELS[type] ?? type,
				count,
				share: Math.round((count / total) * 100)
			}));
	});

	const activeBucket = $derived(
		hoveredIndex !== null ? chartData.buckets[hoveredIndex] ?? null : null
	);

	const errorTotal = $derived(actions.filter((a) => a.status_code >= 400).length);
</script>

<section
	class="rounded-xl bg-[var(--color-surface)] border border-[var(--color-border)] shadow-[var(--shadow-sm)] flex flex-col"
	aria-label="Event volume chart"
>
	<div class="px-5 pt-5 pb-3 flex items-start justify-between gap-4">
		<div>
			<h2 class="text-sm font-medium text-[var(--color-fg)]">Event volume</h2>
			<p class="text-xs text-[var(--color-fg-muted)] mt-0.5 tabular-nums">
				{#if activeBucket}
					<span class="font-mono text-[var(--color-fg)]">{activeBucket.rangeLabel}</span>
					· {activeBucket.count} {activeBucket.count === 1 ? 'event' : 'events'}
					{#if activeBucket.count > 0}
						· {activeBucket.avgMs} ms avg
					{/if}
					{#if activeBucket.errors > 0}
						· <span class="text-[var(--color-negative)]">{activeBucket.errors} errors</span>
					{/if}
				{:else if actions.length > 0}
					Sampled from latest {actions.length} events ({retentionHours}h retention)
					{#if errorTotal > 0}
						· <span class="text-[var(--color-negative)]">{errorTotal} errors</span>
					{/if}
				{:else}
					Last {retentionHours}h telemetry window
				{/if}
			</p>
		</div>

		{#if activeBucket === null && chartData.peakIndex >= 0}
			<span class="text-xs font-mono text-[var(--color-fg-muted)] tabular-nums shrink-0">
				Peak {chartData.buckets[chartData.peakIndex].count}
			</span>
		{/if}
	</div>

	<div class="px-5 pb-4 flex-1 flex flex-col justify-between gap-5">
		{#if loading && actions.length === 0}
			<div class="h-[196px] flex items-center justify-center text-sm text-[var(--color-fg-muted)]">
				Loading activity…
			</div>
		{:else if actions.length === 0}
			<div class="h-[196px] flex items-center justify-center rounded-lg border border-dashed border-[var(--color-border)] text-sm text-[var(--color-fg-muted)]">
				No telemetry events recorded yet
			</div>
		{:else}
			<div class="w-full overflow-hidden">
				<svg
					viewBox="0 0 {CHART_W} {CHART_H}"
					class="w-full h-[196px] overflow-visible"
					role="img"
					aria-label="Hourly event volume bar chart"
					onmouseleave={() => (hoveredIndex = null)}
				>
					<!-- Horizontal gridlines and right-aligned mono ticks -->
					{#each chartData.yTicks as tick (tick)}
						{@const y = PAD_TOP + PLOT_H - (tick / chartData.maxCount) * PLOT_H}
						<line
							x1={PAD_LEFT}
							x2={PAD_LEFT + PLOT_W}
							y1={y}
							y2={y}
							stroke="var(--color-border)"
							stroke-width="1"
						/>
						<text
							x={CHART_W - 2}
							y={y + 4}
							text-anchor="end"
							fill="var(--color-fg-muted)"
							font-family="var(--font-mono)"
							font-size="11"
							style="font-variant-numeric: tabular-nums"
						>
							{tick}
						</text>
					{/each}

					<!-- Bars -->
					{#each chartData.buckets as bucket, i (bucket.key)}
						{@const slotW = PLOT_W / BUCKET_COUNT}
						{@const barW = Math.max(8, slotW - 8)}
						{@const x = PAD_LEFT + i * slotW + (slotW - barW) / 2}
						{@const barH = bucket.count > 0 ? Math.max(4, (bucket.count / chartData.maxCount) * PLOT_H) : 0}
						{@const y = PAD_TOP + PLOT_H - barH}
						{@const isHighlighted = hoveredIndex === i || (hoveredIndex === null && i === chartData.peakIndex)}
						{@const errH = bucket.errors > 0 ? Math.min(barH, Math.max(3, (bucket.errors / bucket.count) * barH)) : 0}

						<!-- svelte-ignore a11y_no_noninteractive_tabindex -->
						<g
							role="button"
							tabindex="0"
							aria-label="{bucket.rangeLabel}: {bucket.count} events"
							class="outline-none cursor-pointer"
							onmouseenter={() => (hoveredIndex = i)}
							onfocus={() => (hoveredIndex = i)}
							onblur={() => (hoveredIndex = null)}
						>
							<!-- Invisible hit target across the full column -->
							<rect
								x={PAD_LEFT + i * slotW}
								y={PAD_TOP}
								width={slotW}
								height={PLOT_H}
								fill={hoveredIndex === i ? 'var(--color-accent-soft)' : 'transparent'}
								rx="4"
							/>

							{#if barH > 0}
								<rect
									{x}
									{y}
									width={barW}
									height={barH}
									rx="3"
									fill={isHighlighted ? 'var(--color-accent)' : 'var(--color-fg-muted)'}
									fill-opacity={isHighlighted ? 1 : 0.28}
								/>
								{#if errH > 0}
									<rect
										{x}
										{y}
										width={barW}
										height={errH}
										rx="2"
										fill="var(--color-negative)"
									/>
								{/if}
							{:else}
								<rect
									{x}
									y={PAD_TOP + PLOT_H - 2}
									width={barW}
									height="2"
									rx="1"
									fill="var(--color-border-strong)"
								/>
							{/if}
						</g>

						{#if i === 0 || i === 6 || i === 12 || i === 18 || i === BUCKET_COUNT - 1}
							<text
								x={x + barW / 2}
								y={CHART_H - 6}
								text-anchor={i === 0 ? 'start' : i === BUCKET_COUNT - 1 ? 'end' : 'middle'}
								fill="var(--color-fg-muted)"
								font-family="var(--font-mono)"
								font-size="11"
								style="font-variant-numeric: tabular-nums"
							>
								{bucket.label}
							</text>
						{/if}
					{/each}
				</svg>
			</div>

			<!-- Ranked category share strip -->
			{#if categoryBreakdown.length > 0}
				<div class="pt-4 border-t border-[var(--color-border)] grid grid-cols-2 sm:grid-cols-5 gap-4">
					{#each categoryBreakdown as cat, idx (cat.type)}
						<div class="space-y-1.5 min-w-0">
							<div class="flex items-baseline justify-between gap-2 text-xs">
								<span class="text-[var(--color-fg-secondary)] truncate">{cat.label}</span>
								<span class="font-mono text-[var(--color-fg)] tabular-nums shrink-0">{cat.count}</span>
							</div>
							<div class="h-1 w-full rounded-full bg-[var(--color-raised)] overflow-hidden">
								<div
									class="h-full rounded-full"
									style="width: {Math.max(4, cat.share)}%; background-color: {idx === 0 ? 'var(--color-accent)' : 'var(--color-fg-muted)'}; opacity: {idx === 0 ? 1 : 0.45}"
								></div>
							</div>
						</div>
					{/each}
				</div>
			{/if}
		{/if}
	</div>
</section>
