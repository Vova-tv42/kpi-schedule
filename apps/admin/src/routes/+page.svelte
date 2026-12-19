<script lang="ts">
	import { onMount } from 'svelte';
	import { serverStatus } from '$lib/server-status-store.svelte';
	import ActivityChart from '$lib/components/ActivityChart.svelte';
	import Modal from '$lib/components/Modal.svelte';
	import { RefreshCw, ArrowUpRight, Copy, Check } from 'lucide-svelte';

	interface TableMeta {
		name: string;
		row_count: number;
	}

	interface ConnectedAcademicGroup {
		academic_group_name: string;
		faculty: string;
		chat_count: number;
	}

	interface BotStats {
		registered_users: number;
		synced_users: number;
		connected_tg_groups: number;
		configured_groups: number;
		academic_groups: ConnectedAcademicGroup[];
	}

	interface ActionItem {
		id: string;
		action_type: string;
		action_name: string;
		status_code: number;
		duration_ms: number;
		metadata: unknown;
		created_at: string;
	}

	const CATEGORY_LABELS: Record<string, string> = {
		telegram_command: 'Command',
		telegram_callback: 'Callback',
		telegram_message: 'Message',
		extension_sync: 'Sync',
		cron_alert: 'Alert',
		admin_action: 'Admin'
	};

	let tables = $state<TableMeta[]>([]);
	let botStats = $state<BotStats | null>(null);
	let allActions = $state<ActionItem[]>([]);
	let totalActionsCount = $state<number>(0);
	let uniqueUsersCount = $state<number>(0);
	let uniqueUsers24hCount = $state<number>(0);
	let retentionHours = $state<number>(72);
	let loading = $state(true);
	let tablesLoading = $state(false);
	let statsLoading = $state(false);
	let error = $state<string | null>(null);

	let selectedPayload = $state<unknown | null>(null);
	let copied = $state(false);

	const recentActions = $derived(allActions.slice(0, 10));
	const totalRows = $derived(tables.reduce((acc, t) => acc + (t.row_count > 0 ? t.row_count : 0), 0));
	const avgDuration = $derived(
		allActions.length > 0
			? Math.round(allActions.reduce((acc, a) => acc + (Number(a.duration_ms) || 0), 0) / allActions.length)
			: 0
	);
	const isSleeping = $derived(serverStatus.data.status === 'sleeping');
	const liveDataMissing = $derived(botStats === null && tables.length === 0);

	async function loadOverviewData() {
		loading = true;
		error = null;

		try {
			const res = await fetch('/api/actions?limit=200');
			if (res.ok) {
				const data = await res.json();
				allActions = data.actions || [];
				totalActionsCount = data.total || 0;
				uniqueUsersCount = data.unique_users || 0;
				uniqueUsers24hCount = data.unique_users_24h || 0;
				retentionHours = data.retention_hours || 72;
			} else {
				error = `Failed to load telemetry (HTTP ${res.status})`;
			}
		} catch (err: unknown) {
			error = err instanceof Error ? err.message : 'Failed to load telemetry';
		}

		if (serverStatus.data.status === 'awake' || tables.length > 0 || botStats !== null) {
			await loadLiveServerData();
		}

		loading = false;
	}

	async function loadLiveServerData() {
		await Promise.all([loadTablesData(), loadBotStats()]);
		serverStatus.checkStatus();
	}

	async function loadBotStats() {
		statsLoading = true;
		try {
			const res = await fetch('/api/stats');
			if (res.ok) {
				botStats = await res.json();
			}
		} catch {
			// Leave card in unloaded state
		} finally {
			statsLoading = false;
		}
	}

	async function loadTablesData() {
		tablesLoading = true;
		try {
			const res = await fetch('/api/main-db/tables');
			if (res.ok) {
				const data = await res.json();
				tables = data.tables || [];
			}
		} catch {
			// Leave card in unloaded state
		} finally {
			tablesLoading = false;
		}
	}

	async function copyPayload() {
		if (selectedPayload === null) return;
		try {
			await navigator.clipboard.writeText(JSON.stringify(selectedPayload, null, 2));
			copied = true;
			setTimeout(() => (copied = false), 1500);
		} catch {
			// Clipboard unavailable
		}
	}

	onMount(() => {
		loadOverviewData();
	});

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
</script>

<svelte:head>
	<title>Overview · KPI Schedule Admin</title>
</svelte:head>

<div class="space-y-6 page-enter">
	<!-- Page header -->
	<div class="flex flex-wrap items-center justify-between gap-4">
		<h1 class="text-2xl font-medium text-[var(--color-fg)] tracking-[-0.015em]">Overview</h1>

		<div class="flex items-center gap-2">
			{#if isSleeping && liveDataMissing}
				<button
					type="button"
					onclick={loadLiveServerData}
					disabled={statsLoading || tablesLoading}
					class="h-9 px-4 rounded-lg bg-[var(--color-btn-primary)] hover:bg-[var(--color-btn-primary-hover)] text-sm font-medium text-[var(--color-btn-primary-fg)] transition-colors duration-150 cursor-pointer disabled:opacity-50 active:scale-[0.98]"
				>
					{statsLoading || tablesLoading ? 'Waking…' : 'Wake & load live data'}
				</button>
			{/if}

			<button
				type="button"
				onclick={loadOverviewData}
				disabled={loading}
				class="h-9 px-3.5 rounded-lg border border-[var(--color-border)] bg-[var(--color-surface)] hover:bg-[var(--color-hover)] text-sm font-medium text-[var(--color-fg)] inline-flex items-center gap-2 transition-colors duration-150 cursor-pointer disabled:opacity-50"
			>
				<RefreshCw size={15} strokeWidth={1.5} class={loading ? 'animate-spin' : ''} />
				<span>Refresh</span>
			</button>
		</div>
	</div>

	{#if error}
		<div class="px-4 py-3 rounded-xl border border-[color-mix(in_srgb,var(--color-negative)_25%,transparent)] bg-[var(--color-negative-soft)] text-sm text-[var(--color-negative)]">
			{error}
		</div>
	{/if}

	<!-- Row 1: 4 compact KPI cards (numbers only) -->
	<div class="grid grid-cols-2 xl:grid-cols-4 gap-4">
		<div class="p-5 rounded-xl bg-[var(--color-surface)] border border-[var(--color-border)] shadow-[var(--shadow-sm)]">
			<div class="text-xs text-[var(--color-fg-secondary)]">Unique users</div>
			<div class="mt-2 text-[28px] font-medium leading-none tabular-nums text-[var(--color-fg)]">
				{uniqueUsers24hCount.toLocaleString()}
			</div>
			<div class="mt-2 text-xs text-[var(--color-fg-muted)] tabular-nums">
				Last 24h · {uniqueUsersCount.toLocaleString()} in {retentionHours}h
			</div>
		</div>

		<div class="p-5 rounded-xl bg-[var(--color-surface)] border border-[var(--color-border)] shadow-[var(--shadow-sm)]">
			<div class="text-xs text-[var(--color-fg-secondary)]">Registered users</div>
			<div class="mt-2 text-[28px] font-medium leading-none tabular-nums text-[var(--color-fg)]">
				{#if botStats !== null}
					{botStats.registered_users.toLocaleString()}
				{:else if isSleeping}
					<span class="text-lg font-medium text-[var(--color-warning)]">Standby</span>
				{:else}
					<span class="text-[var(--color-fg-muted)]">—</span>
				{/if}
			</div>
			<div class="mt-2 text-xs text-[var(--color-fg-muted)] tabular-nums">
				{#if botStats !== null}
					{botStats.synced_users.toLocaleString()} synced
				{:else}
					Main server
				{/if}
			</div>
		</div>

		<div class="p-5 rounded-xl bg-[var(--color-surface)] border border-[var(--color-border)] shadow-[var(--shadow-sm)]">
			<div class="text-xs text-[var(--color-fg-secondary)]">Connected groups</div>
			<div class="mt-2 text-[28px] font-medium leading-none tabular-nums text-[var(--color-fg)]">
				{#if botStats !== null}
					{botStats.connected_tg_groups.toLocaleString()}
				{:else if isSleeping}
					<span class="text-lg font-medium text-[var(--color-warning)]">Standby</span>
				{:else}
					<span class="text-[var(--color-fg-muted)]">—</span>
				{/if}
			</div>
			<div class="mt-2 text-xs text-[var(--color-fg-muted)] tabular-nums">
				{#if botStats !== null}
					{botStats.configured_groups.toLocaleString()} configured
				{:else}
					Telegram chats
				{/if}
			</div>
		</div>

		<div class="p-5 rounded-xl bg-[var(--color-surface)] border border-[var(--color-border)] shadow-[var(--shadow-sm)]">
			<div class="text-xs text-[var(--color-fg-secondary)]">Events</div>
			<div class="mt-2 text-[28px] font-medium leading-none tabular-nums text-[var(--color-fg)]">
				{totalActionsCount.toLocaleString()}
			</div>
			<div class="mt-2 text-xs text-[var(--color-fg-muted)] tabular-nums">
				Last {retentionHours}h · {avgDuration} ms avg
			</div>
		</div>
	</div>

	<!-- Row 2: Activity chart (2/3) + Academic groups (1/3) -->
	<div class="grid grid-cols-1 xl:grid-cols-3 gap-6">
		<div class="xl:col-span-2">
			<ActivityChart actions={allActions} {loading} {retentionHours} />
		</div>

		<section class="rounded-xl bg-[var(--color-surface)] border border-[var(--color-border)] shadow-[var(--shadow-sm)] flex flex-col">
			<div class="px-5 py-4 border-b border-[var(--color-border)] flex items-center justify-between gap-2">
				<h2 class="text-sm font-medium text-[var(--color-fg)]">Academic groups</h2>
				{#if botStats !== null}
					<span class="text-xs font-mono text-[var(--color-fg-muted)] tabular-nums">
						{botStats.connected_tg_groups} {botStats.connected_tg_groups === 1 ? 'chat' : 'chats'}
					</span>
				{/if}
			</div>

			<div class="p-5 flex-1 flex flex-col">
				{#if statsLoading}
					<div class="flex-1 flex items-center justify-center py-8 text-sm text-[var(--color-fg-muted)]">
						Loading groups…
					</div>
				{:else if botStats === null}
					<div class="flex-1 flex flex-col items-center justify-center text-center gap-3 py-8">
						<p class="text-sm text-[var(--color-fg-muted)]">
							{isSleeping ? 'Server is in standby.' : 'Live group stats not loaded.'}
						</p>
						<button
							type="button"
							onclick={loadLiveServerData}
							class="h-8 px-3 rounded-lg border border-[var(--color-border)] bg-[var(--color-raised)] hover:bg-[var(--color-hover)] text-xs font-medium text-[var(--color-fg)] transition-colors duration-150 cursor-pointer"
						>
							{isSleeping ? 'Wake & load' : 'Load stats'}
						</button>
					</div>
				{:else if botStats.academic_groups.length === 0}
					<div class="flex-1 flex items-center justify-center py-8 text-sm text-[var(--color-fg-muted)]">
						No connected chats yet
					</div>
				{:else}
					<ul class="divide-y divide-[var(--color-border)] max-h-[260px] overflow-y-auto -my-1">
						{#each botStats.academic_groups as grp (`${grp.academic_group_name}:${grp.faculty}`)}
							<li class="py-2.5 flex items-center justify-between gap-3">
								<div class="min-w-0">
									<div class="font-mono text-sm text-[var(--color-fg)] truncate">
										{grp.academic_group_name}
									</div>
									{#if grp.faculty}
										<div class="text-xs text-[var(--color-fg-muted)] truncate">{grp.faculty}</div>
									{/if}
								</div>
								<span class="font-mono text-xs text-[var(--color-fg-secondary)] tabular-nums shrink-0">
									×{grp.chat_count}
								</span>
							</li>
						{/each}
					</ul>
				{/if}
			</div>
		</section>
	</div>

	<!-- Row 3: Recent activity (2/3) + Database tables (1/3) -->
	<div class="grid grid-cols-1 xl:grid-cols-3 gap-6">
		<section class="xl:col-span-2 rounded-xl bg-[var(--color-surface)] border border-[var(--color-border)] shadow-[var(--shadow-sm)] flex flex-col overflow-hidden">
			<div class="px-5 py-4 border-b border-[var(--color-border)] flex items-center justify-between gap-2">
				<h2 class="text-sm font-medium text-[var(--color-fg)]">Recent activity</h2>
				<a
					href="/actions"
					class="text-xs font-medium text-[var(--color-fg-secondary)] hover:text-[var(--color-fg)] inline-flex items-center gap-1 transition-colors duration-150"
				>
					<span>View all</span>
					<ArrowUpRight size={14} strokeWidth={1.5} />
				</a>
			</div>

			{#if loading && recentActions.length === 0}
				<div class="px-5 py-10 text-center text-sm text-[var(--color-fg-muted)]">
					Loading recent events…
				</div>
			{:else if recentActions.length === 0}
				<div class="px-5 py-10 text-center text-sm text-[var(--color-fg-muted)]">
					No events recorded yet
				</div>
			{:else}
				<!-- svelte-ignore a11y_no_noninteractive_tabindex -->
				<div class="table-region" tabindex="0" role="region" aria-label="Recent activity">
					<table class="w-full text-left border-collapse">
						<thead>
							<tr class="border-b border-[var(--color-border)] text-xs text-[var(--color-fg-muted)]">
								<th class="py-2.5 px-5 font-medium whitespace-nowrap">Time</th>
								<th class="py-2.5 px-4 font-medium">Event</th>
								<th class="py-2.5 px-4 font-medium hidden sm:table-cell">Category</th>
								<th class="py-2.5 px-4 font-medium text-right whitespace-nowrap">Status</th>
								<th class="py-2.5 px-5 font-medium text-right whitespace-nowrap">Latency</th>
							</tr>
						</thead>
						<tbody class="divide-y divide-[var(--color-border)] text-sm">
							{#each recentActions as act (act.id)}
								{@const hasMeta = act.metadata !== null && act.metadata !== undefined}
								<tr
									class="h-10 transition-colors duration-150 {hasMeta
										? 'hover:bg-[var(--color-hover)] cursor-pointer'
										: 'hover:bg-[var(--color-raised)]/60'}"
									onclick={() => {
										if (hasMeta) {
											selectedPayload = act.metadata;
											copied = false;
										}
									}}
								>
									<td class="py-2 px-5 font-mono text-xs text-[var(--color-fg-muted)] tabular-nums whitespace-nowrap">
										{formatTime(act.created_at)}
									</td>
									<td class="py-2 px-4 font-mono text-xs text-[var(--color-fg)] max-w-[260px] truncate">
										{act.action_name}
									</td>
									<td class="py-2 px-4 text-xs text-[var(--color-fg-secondary)] hidden sm:table-cell whitespace-nowrap">
										{CATEGORY_LABELS[act.action_type] ?? act.action_type}
									</td>
									<td
										class="py-2 px-4 font-mono text-xs text-right tabular-nums whitespace-nowrap {act.status_code >= 400
											? 'text-[var(--color-negative)]'
											: 'text-[var(--color-positive)]'}"
									>
										{act.status_code}
									</td>
									<td class="py-2 px-5 font-mono text-xs text-right text-[var(--color-fg-secondary)] tabular-nums whitespace-nowrap">
										{act.duration_ms} ms
									</td>
								</tr>
							{/each}
						</tbody>
					</table>
				</div>
			{/if}
		</section>

		<section class="rounded-xl bg-[var(--color-surface)] border border-[var(--color-border)] shadow-[var(--shadow-sm)] flex flex-col">
			<div class="px-5 py-4 border-b border-[var(--color-border)] flex items-center justify-between gap-2">
				<div class="flex items-baseline gap-2 min-w-0">
					<h2 class="text-sm font-medium text-[var(--color-fg)]">Database tables</h2>
					{#if tables.length > 0}
						<span class="text-xs font-mono text-[var(--color-fg-muted)] tabular-nums">
							{totalRows.toLocaleString()}
						</span>
					{/if}
				</div>
				<a
					href="/database"
					class="text-xs font-medium text-[var(--color-fg-secondary)] hover:text-[var(--color-fg)] inline-flex items-center gap-1 transition-colors duration-150 shrink-0"
				>
					<span>Open</span>
					<ArrowUpRight size={14} strokeWidth={1.5} />
				</a>
			</div>

			<div class="p-3 flex-1 flex flex-col">
				{#if tablesLoading}
					<div class="flex-1 flex items-center justify-center py-8 text-sm text-[var(--color-fg-muted)]">
						Loading tables…
					</div>
				{:else if tables.length === 0}
					<div class="flex-1 flex flex-col items-center justify-center text-center gap-3 py-8 px-2">
						<p class="text-sm text-[var(--color-fg-muted)]">
							{isSleeping ? 'Server is in standby.' : 'No tables loaded.'}
						</p>
						{#if isSleeping}
							<button
								type="button"
								onclick={loadLiveServerData}
								class="h-8 px-3 rounded-lg border border-[var(--color-border)] bg-[var(--color-raised)] hover:bg-[var(--color-hover)] text-xs font-medium text-[var(--color-fg)] transition-colors duration-150 cursor-pointer"
							>
								Wake & load
							</button>
						{/if}
					</div>
				{:else}
					<ul class="space-y-0.5 max-h-[360px] overflow-y-auto">
						{#each tables as table (table.name)}
							<li>
								<a
									href="/database/{table.name}"
									class="h-9 px-3 rounded-lg flex items-center justify-between gap-3 text-sm hover:bg-[var(--color-hover)] transition-colors duration-150"
								>
									<span class="font-mono text-xs text-[var(--color-fg)] truncate">{table.name}</span>
									<span class="font-mono text-xs text-[var(--color-fg-muted)] tabular-nums shrink-0">
										{table.row_count < 0 ? '—' : table.row_count.toLocaleString()}
									</span>
								</a>
							</li>
						{/each}
					</ul>
				{/if}
			</div>
		</section>
	</div>
</div>

<Modal
	open={selectedPayload !== null}
	title="Event payload"
	onClose={() => {
		selectedPayload = null;
		copied = false;
	}}
>
	<div class="rounded-lg bg-[var(--color-canvas)] border border-[var(--color-border)] p-4 overflow-x-auto max-h-80">
		<pre class="font-mono text-xs text-[var(--color-fg)] leading-relaxed">{JSON.stringify(selectedPayload, null, 2)}</pre>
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
				selectedPayload = null;
				copied = false;
			}}
			class="h-9 px-4 rounded-lg bg-[var(--color-btn-primary)] hover:bg-[var(--color-btn-primary-hover)] text-sm font-medium text-[var(--color-btn-primary-fg)] transition-colors duration-150 cursor-pointer"
		>
			Close
		</button>
	{/snippet}
</Modal>
