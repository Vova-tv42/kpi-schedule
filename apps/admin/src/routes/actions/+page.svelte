<script lang="ts">
	import { onMount, onDestroy } from 'svelte';
	import Modal from '$lib/components/Modal.svelte';
	import Badge from '$lib/components/Badge.svelte';
	import { RefreshCw, Search, ChevronLeft, ChevronRight, Copy, Check } from 'lucide-svelte';

	interface ActionItem {
		id: string;
		action_type: string;
		action_name: string;
		status_code: number;
		duration_ms: number;
		metadata: unknown;
		created_at: string;
	}

	const CATEGORIES: { value: string; label: string }[] = [
		{ value: '', label: 'All' },
		{ value: 'telegram_command', label: 'Commands' },
		{ value: 'telegram_callback', label: 'Callbacks' },
		{ value: 'telegram_message', label: 'Messages' },
		{ value: 'extension_sync', label: 'Syncs' },
		{ value: 'cron_alert', label: 'Alerts' },
		{ value: 'admin_action', label: 'Admin' }
	];

	const CATEGORY_BADGE: Record<string, 'cyan' | 'emerald' | 'violet' | 'lime' | 'slate'> = {
		telegram_command: 'cyan',
		telegram_callback: 'slate',
		telegram_message: 'slate',
		extension_sync: 'emerald',
		cron_alert: 'violet',
		admin_action: 'lime'
	};

	const CATEGORY_NAME: Record<string, string> = {
		telegram_command: 'Command',
		telegram_callback: 'Callback',
		telegram_message: 'Message',
		extension_sync: 'Sync',
		cron_alert: 'Alert',
		admin_action: 'Admin'
	};

	let actions = $state<ActionItem[]>([]);
	let total = $state<number>(0);
	let uniqueUsers = $state<number>(0);
	let uniqueUsers24h = $state<number>(0);
	let retentionHours = $state<number>(72);
	let limit = $state<number>(50);
	let offset = $state<number>(0);
	let isLoading = $state<boolean>(true);
	let autoRefresh = $state<boolean>(true);
	let autoRefreshTimer: ReturnType<typeof setInterval> | null = null;

	let filterType = $state<string>('');
	let filterStatus = $state<string>('');
	let searchQuery = $state<string>('');
	let selectedMetadata = $state<unknown | null>(null);
	let copied = $state(false);

	async function loadActions() {
		isLoading = true;
		try {
			const params = new URLSearchParams({
				limit: String(limit),
				offset: String(offset)
			});
			if (filterType) params.set('action_type', filterType);
			if (filterStatus) params.set('status', filterStatus);
			if (searchQuery.trim()) params.set('search', searchQuery.trim());

			const res = await fetch(`/api/actions?${params.toString()}`);
			if (res.ok) {
				const data = await res.json();
				actions = data.actions || [];
				total = data.total || 0;
				uniqueUsers = data.unique_users || 0;
				uniqueUsers24h = data.unique_users_24h || 0;
				retentionHours = data.retention_hours || 72;
			}
		} catch {
			// Keep existing rows visible on transient poll failure
		} finally {
			isLoading = false;
		}
	}

	function handleSearch(e?: SubmitEvent) {
		e?.preventDefault();
		offset = 0;
		loadActions();
	}

	function setFilterType(type: string) {
		filterType = type;
		offset = 0;
		loadActions();
	}

	function setFilterStatus(st: string) {
		filterStatus = st;
		offset = 0;
		loadActions();
	}

	$effect(() => {
		if (autoRefreshTimer) {
			clearInterval(autoRefreshTimer);
			autoRefreshTimer = null;
		}
		if (autoRefresh) {
			autoRefreshTimer = setInterval(() => {
				loadActions();
			}, 8000);
		}
		return () => {
			if (autoRefreshTimer) clearInterval(autoRefreshTimer);
		};
	});

	onMount(() => {
		loadActions();
	});

	onDestroy(() => {
		if (autoRefreshTimer) clearInterval(autoRefreshTimer);
	});

	const successCount = $derived(actions.filter((a) => a.status_code >= 200 && a.status_code < 300).length);
	const successRate = $derived(actions.length > 0 ? Math.round((successCount / actions.length) * 100) : 100);
	const avgDuration = $derived(
		actions.length > 0
			? Math.round(actions.reduce((acc, a) => acc + (Number(a.duration_ms) || 0), 0) / actions.length)
			: 0
	);
	const errorCount = $derived(actions.filter((a) => a.status_code >= 400).length);
	const hasActiveFilter = $derived(!!filterType || !!filterStatus || !!searchQuery.trim());

	async function copyPayload() {
		if (selectedMetadata === null) return;
		try {
			await navigator.clipboard.writeText(JSON.stringify(selectedMetadata, null, 2));
			copied = true;
			setTimeout(() => (copied = false), 1500);
		} catch {
			// Clipboard unavailable
		}
	}

	function formatTime(iso: string) {
		try {
			return new Date(iso).toLocaleTimeString([], {
				hour12: false,
				hour: '2-digit',
				minute: '2-digit',
				second: '2-digit'
			});
		} catch {
			return iso;
		}
	}

	function formatRelativeTime(dateStr: string) {
		try {
			const diff = Math.max(0, (Date.now() - new Date(dateStr).getTime()) / 1000);
			if (diff < 60) return `${Math.floor(diff)}s ago`;
			if (diff < 3600) return `${Math.floor(diff / 60)}m ago`;
			if (diff < 86400) return `${Math.floor(diff / 3600)}h ago`;
			return `${Math.floor(diff / 86400)}d ago`;
		} catch {
			return dateStr;
		}
	}
</script>

<svelte:head>
	<title>Activity · KPI Schedule Admin</title>
</svelte:head>

<div class="space-y-6 page-enter">
	<!-- Header -->
	<div class="flex flex-wrap items-center justify-between gap-4">
		<h1 class="text-2xl font-medium text-[var(--color-fg)] tracking-[-0.015em]">Activity</h1>

		<div class="flex items-center gap-2">
			<button
				type="button"
				onclick={() => (autoRefresh = !autoRefresh)}
				aria-pressed={autoRefresh}
				class="h-9 px-3 rounded-lg border text-sm font-medium inline-flex items-center gap-2 transition-colors duration-150 cursor-pointer {autoRefresh
					? 'border-[color-mix(in_srgb,var(--color-positive)_30%,transparent)] bg-[var(--color-positive-soft)] text-[var(--color-positive)]'
					: 'border-[var(--color-border)] bg-[var(--color-surface)] text-[var(--color-fg-secondary)] hover:bg-[var(--color-hover)] hover:text-[var(--color-fg)]'}"
			>
				<span
					class="w-1.5 h-1.5 rounded-full shrink-0"
					style="background-color: {autoRefresh ? 'var(--color-positive)' : 'var(--color-fg-muted)'}"
				></span>
				<span>{autoRefresh ? 'Live 8s' : 'Paused'}</span>
			</button>

			<button
				type="button"
				onclick={loadActions}
				disabled={isLoading}
				class="h-9 px-3.5 rounded-lg border border-[var(--color-border)] bg-[var(--color-surface)] hover:bg-[var(--color-hover)] text-sm font-medium text-[var(--color-fg)] inline-flex items-center gap-2 transition-colors duration-150 cursor-pointer disabled:opacity-50"
			>
				<RefreshCw size={15} strokeWidth={1.5} class={isLoading ? 'animate-spin' : ''} />
				<span>Refresh</span>
			</button>
		</div>
	</div>

	<!-- Stats row -->
	<div class="grid grid-cols-2 lg:grid-cols-4 gap-4">
		<div class="p-5 rounded-xl bg-[var(--color-surface)] border border-[var(--color-border)] shadow-[var(--shadow-sm)]">
			<div class="text-xs text-[var(--color-fg-secondary)]">Unique users</div>
			<div class="mt-2 text-[28px] font-medium leading-none tabular-nums text-[var(--color-fg)]">
				{uniqueUsers.toLocaleString()}
			</div>
			<div class="mt-2 text-xs text-[var(--color-fg-muted)] tabular-nums">
				{hasActiveFilter
					? `Filtered · ${uniqueUsers24h.toLocaleString()} in 24h`
					: `${uniqueUsers24h.toLocaleString()} in 24h · ${retentionHours}h window`}
			</div>
		</div>

		<div class="p-5 rounded-xl bg-[var(--color-surface)] border border-[var(--color-border)] shadow-[var(--shadow-sm)]">
			<div class="text-xs text-[var(--color-fg-secondary)]">Matching events</div>
			<div class="mt-2 text-[28px] font-medium leading-none tabular-nums text-[var(--color-fg)]">
				{total.toLocaleString()}
			</div>
			<div class="mt-2 text-xs text-[var(--color-fg-muted)] tabular-nums">
				Showing {actions.length} per page
			</div>
		</div>

		<div class="p-5 rounded-xl bg-[var(--color-surface)] border border-[var(--color-border)] shadow-[var(--shadow-sm)]">
			<div class="text-xs text-[var(--color-fg-secondary)]">Avg latency</div>
			<div class="mt-2 text-[28px] font-medium leading-none tabular-nums text-[var(--color-fg)]">
				{avgDuration} <span class="text-sm font-normal text-[var(--color-fg-muted)]">ms</span>
			</div>
			<div class="mt-2 text-xs text-[var(--color-fg-muted)]">Current page</div>
		</div>

		<div class="p-5 rounded-xl bg-[var(--color-surface)] border border-[var(--color-border)] shadow-[var(--shadow-sm)]">
			<div class="text-xs text-[var(--color-fg-secondary)]">Success rate</div>
			<div
				class="mt-2 text-[28px] font-medium leading-none tabular-nums {successRate >= 95
					? 'text-[var(--color-positive)]'
					: 'text-[var(--color-warning)]'}"
			>
				{successRate}%
			</div>
			<div class="mt-2 text-xs text-[var(--color-fg-muted)] tabular-nums">
				{errorCount > 0 ? `${errorCount} errors on page` : 'No errors on page'}
			</div>
		</div>
	</div>

	<!-- Unified filter + table card -->
	<div class="rounded-xl bg-[var(--color-surface)] border border-[var(--color-border)] shadow-[var(--shadow-sm)] overflow-hidden">
		<!-- Category tabs -->
		<div class="px-5 border-b border-[var(--color-border)] flex items-center gap-5 overflow-x-auto">
			{#each CATEGORIES as cat (cat.value)}
				<button
					type="button"
					onclick={() => setFilterType(cat.value)}
					aria-pressed={filterType === cat.value}
					class="relative py-3 text-sm font-medium whitespace-nowrap shrink-0 transition-colors duration-150 cursor-pointer {filterType === cat.value
						? 'text-[var(--color-fg)]'
						: 'text-[var(--color-fg-secondary)] hover:text-[var(--color-fg)]'}"
				>
					{cat.label}
					{#if filterType === cat.value}
						<span class="absolute inset-x-0 bottom-0 h-[2px] bg-[var(--color-accent)]"></span>
					{/if}
				</button>
			{/each}
		</div>

		<!-- Search & status filter bar -->
		<form
			onsubmit={handleSearch}
			class="px-5 py-3 border-b border-[var(--color-border)] bg-[var(--color-canvas)]/50 flex flex-col sm:flex-row items-stretch sm:items-center gap-2.5"
		>
			<div class="relative flex-1">
				<Search
					size={15}
					strokeWidth={1.5}
					class="absolute left-3 top-1/2 -translate-y-1/2 text-[var(--color-fg-muted)] pointer-events-none"
				/>
				<input
					type="search"
					bind:value={searchQuery}
					placeholder="Search events"
					class="w-full h-9 pl-9 pr-3 rounded-lg border border-[var(--color-border)] bg-[var(--color-surface)] text-sm text-[var(--color-fg)] placeholder:text-[var(--color-fg-muted)] focus:outline-none focus:border-[var(--color-accent)]"
				/>
			</div>

			<div class="flex items-center gap-2">
				<select
					value={filterStatus}
					onchange={(e) => setFilterStatus(e.currentTarget.value)}
					aria-label="Filter by HTTP status"
					class="h-9 px-3 rounded-lg border border-[var(--color-border)] bg-[var(--color-surface)] text-sm text-[var(--color-fg)] focus:outline-none focus:border-[var(--color-accent)] cursor-pointer"
				>
					<option value="">All statuses</option>
					<option value="200">200 OK</option>
					<option value="500">500 Error</option>
				</select>

				<button
					type="submit"
					class="h-9 px-3.5 rounded-lg border border-[var(--color-border)] bg-[var(--color-surface)] hover:bg-[var(--color-hover)] text-sm font-medium text-[var(--color-fg)] transition-colors duration-150 cursor-pointer shrink-0"
				>
					Filter
				</button>
			</div>
		</form>

		<!-- Table -->
		<!-- svelte-ignore a11y_no_noninteractive_tabindex -->
		<div class="table-region" tabindex="0" role="region" aria-label="Activity stream">
			<table class="w-full text-left border-collapse">
				<thead>
					<tr class="border-b border-[var(--color-border)] bg-[var(--color-canvas)]/40 text-xs text-[var(--color-fg-muted)]">
						<th class="py-2.5 px-5 font-medium whitespace-nowrap">Time</th>
						<th class="py-2.5 px-4 font-medium whitespace-nowrap">Category</th>
						<th class="py-2.5 px-4 font-medium">Event</th>
						<th class="py-2.5 px-4 font-medium text-right whitespace-nowrap">Status</th>
						<th class="py-2.5 px-4 font-medium text-right whitespace-nowrap">Latency</th>
						<th class="py-2.5 px-5 font-medium text-right whitespace-nowrap">Payload</th>
					</tr>
				</thead>
				<tbody class="divide-y divide-[var(--color-border)] text-sm">
					{#if isLoading && actions.length === 0}
						<tr>
							<td colspan="6" class="py-12 text-center text-sm text-[var(--color-fg-muted)]">
								Loading activity…
							</td>
						</tr>
					{:else if actions.length === 0}
						<tr>
							<td colspan="6" class="py-12 text-center text-sm text-[var(--color-fg-muted)]">
								No events match the current filters
							</td>
						</tr>
					{:else}
						{#each actions as act (act.id)}
							<tr class="hover:bg-[var(--color-hover)]/60 transition-colors duration-150">
								<td class="py-2.5 px-5 whitespace-nowrap">
									<div class="text-xs text-[var(--color-fg)] tabular-nums">
										{formatRelativeTime(act.created_at)}
									</div>
									<div class="font-mono text-[11px] text-[var(--color-fg-muted)] tabular-nums">
										{formatTime(act.created_at)}
									</div>
								</td>
								<td class="py-2.5 px-4 whitespace-nowrap">
									<Badge variant={CATEGORY_BADGE[act.action_type] ?? 'slate'}>
										{CATEGORY_NAME[act.action_type] ?? act.action_type}
									</Badge>
								</td>
								<td class="py-2.5 px-4 font-mono text-xs text-[var(--color-fg)] max-w-[360px] truncate">
									{act.action_name}
								</td>
								<td
									class="py-2.5 px-4 font-mono text-xs text-right tabular-nums whitespace-nowrap {act.status_code >= 200 && act.status_code < 300
										? 'text-[var(--color-positive)]'
										: act.status_code >= 400 && act.status_code < 500
											? 'text-[var(--color-warning)]'
											: 'text-[var(--color-negative)]'}"
								>
									{act.status_code}
								</td>
								<td class="py-2.5 px-4 font-mono text-xs text-right text-[var(--color-fg-secondary)] tabular-nums whitespace-nowrap">
									{act.duration_ms} ms
								</td>
								<td class="py-2.5 px-5 text-right whitespace-nowrap">
									{#if act.metadata}
										<button
											type="button"
											onclick={() => {
												selectedMetadata = act.metadata;
												copied = false;
											}}
											class="h-7 px-2.5 rounded-md border border-[var(--color-border)] bg-[var(--color-surface)] hover:bg-[var(--color-hover)] text-xs font-medium text-[var(--color-fg-secondary)] hover:text-[var(--color-fg)] transition-colors duration-150 cursor-pointer"
										>
											View
										</button>
									{:else}
										<span class="text-[var(--color-fg-muted)]">—</span>
									{/if}
								</td>
							</tr>
						{/each}
					{/if}
				</tbody>
			</table>
		</div>

		<!-- Pagination -->
		<div class="border-t border-[var(--color-border)] px-5 py-3 flex items-center justify-between gap-4 text-xs text-[var(--color-fg-secondary)]">
			<span class="tabular-nums">
				{#if total === 0}
					0 events
				{:else}
					{offset + 1}–{Math.min(offset + actions.length, total)} of {total.toLocaleString()}
				{/if}
			</span>

			<div class="flex items-center gap-1.5">
				<button
					type="button"
					aria-label="Previous page"
					onclick={() => {
						if (offset >= limit) {
							offset -= limit;
							loadActions();
						}
					}}
					disabled={offset === 0}
					class="h-8 w-8 inline-flex items-center justify-center rounded-lg border border-[var(--color-border)] bg-[var(--color-surface)] hover:bg-[var(--color-hover)] disabled:opacity-40 disabled:cursor-not-allowed transition-colors duration-150 cursor-pointer"
				>
					<ChevronLeft size={15} strokeWidth={1.5} />
				</button>
				<button
					type="button"
					aria-label="Next page"
					onclick={() => {
						if (offset + limit < total) {
							offset += limit;
							loadActions();
						}
					}}
					disabled={offset + limit >= total}
					class="h-8 w-8 inline-flex items-center justify-center rounded-lg border border-[var(--color-border)] bg-[var(--color-surface)] hover:bg-[var(--color-hover)] disabled:opacity-40 disabled:cursor-not-allowed transition-colors duration-150 cursor-pointer"
				>
					<ChevronRight size={15} strokeWidth={1.5} />
				</button>
			</div>
		</div>
	</div>
</div>

<Modal
	open={selectedMetadata !== null}
	title="Event payload"
	description="Identifiers are scrubbed at source."
	onClose={() => {
		selectedMetadata = null;
		copied = false;
	}}
>
	<div class="rounded-lg bg-[var(--color-canvas)] border border-[var(--color-border)] p-4 overflow-x-auto max-h-80">
		<pre class="font-mono text-xs text-[var(--color-fg)] leading-relaxed">{JSON.stringify(selectedMetadata, null, 2)}</pre>
	</div>

	{#snippet footer()}
		<button
			type="button"
			onclick={copyPayload}
			class="h-9 px-3.5 rounded-lg border border-[var(--color-border)] bg-[var(--color-surface)] hover:bg-[var(--color-hover)] text-sm font-medium text-[var(--color-fg)] inline-flex items-center gap-1.5 transition-colors duration-150 cursor-pointer"
		>
			{#if copied}
				<Check size={14} strokeWidth={1.5} class="text-[var(--color-positive)]" />
				<span>Copied</span>
			{:else}
				<Copy size={14} strokeWidth={1.5} />
				<span>Copy JSON</span>
			{/if}
		</button>
		<button
			type="button"
			onclick={() => {
				selectedMetadata = null;
				copied = false;
			}}
			class="h-9 px-4 rounded-lg bg-[var(--color-btn-primary)] hover:bg-[var(--color-btn-primary-hover)] text-sm font-medium text-[var(--color-btn-primary-fg)] transition-colors duration-150 cursor-pointer"
		>
			Close
		</button>
	{/snippet}
</Modal>
