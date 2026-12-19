<script lang="ts">
	import { onMount } from 'svelte';
	import { goto } from '$app/navigation';
	import { page } from '$app/state';
	import { serverStatus } from '$lib/server-status-store.svelte';
	import DatabaseHeader from '$lib/components/DatabaseHeader.svelte';
	import ServerInterlockModal from '$lib/components/ServerInterlockModal.svelte';
	import { RefreshCw, ArrowRight, Search } from 'lucide-svelte';

	interface TableMeta {
		name: string;
		row_count: number;
	}

	const user = $derived(page.data.user);

	let tables = $state<TableMeta[]>([]);
	let isLoading = $state<boolean>(false);
	let error = $state<string | null>(null);
	let showInterlock = $state<boolean>(false);
	let hasAwakened = $state<boolean>(false);
	let tableFilter = $state<string>('');

	const filteredTables = $derived(
		tableFilter.trim()
			? tables.filter((t) => t.name.toLowerCase().includes(tableFilter.trim().toLowerCase()))
			: tables
	);

	async function fetchTables() {
		isLoading = true;
		error = null;
		try {
			const res = await fetch('/api/main-db/tables');
			if (res.ok) {
				const data = await res.json();
				tables = data.tables || [];
				serverStatus.checkStatus();
			} else {
				const errData = await res.json().catch(() => null);
				error = errData?.message || `HTTP ${res.status}`;
			}
		} catch (err: unknown) {
			error = err instanceof Error ? err.message : 'Failed to load tables';
		} finally {
			isLoading = false;
		}
	}

	function attemptLoad() {
		if (serverStatus.data.status === 'sleeping' && !hasAwakened) {
			showInterlock = true;
			return;
		}
		fetchTables();
	}

	function handleProceedWake() {
		showInterlock = false;
		hasAwakened = true;
		fetchTables();
	}

	function handleCancelWake() {
		showInterlock = false;
		goto('/actions');
	}

	onMount(() => {
		if (serverStatus.data.status === 'loading') {
			serverStatus.checkStatus().then(() => {
				attemptLoad();
			});
		} else {
			attemptLoad();
		}
	});
</script>

<svelte:head>
	<title>Database · KPI Schedule Admin</title>
</svelte:head>

<div class="space-y-6 page-enter">
	<DatabaseHeader activeTab="tables" {user}>
		{#snippet actions()}
			<button
				type="button"
				onclick={attemptLoad}
				disabled={isLoading}
				class="h-9 px-3.5 rounded-lg border border-[var(--color-border)] bg-[var(--color-surface)] hover:bg-[var(--color-hover)] text-sm font-medium text-[var(--color-fg)] inline-flex items-center gap-2 transition-colors duration-150 cursor-pointer disabled:opacity-50"
			>
				<RefreshCw size={15} strokeWidth={1.5} class={isLoading ? 'animate-spin' : ''} />
				<span>Refresh</span>
			</button>
		{/snippet}
	</DatabaseHeader>

	{#if serverStatus.data.status === 'sleeping' && tables.length === 0 && !isLoading}
		<div class="rounded-xl bg-[var(--color-surface)] border border-[var(--color-border)] p-6 space-y-4 max-w-xl shadow-[var(--shadow-sm)]">
			<div class="space-y-1">
				<h2 class="text-base font-medium text-[var(--color-fg)]">Server is in standby</h2>
				<p class="text-sm text-[var(--color-fg-secondary)] leading-relaxed">
					Loading SQLite tables wakes the Fly.io server (~500 ms) and keeps it active for 15 minutes.
				</p>
			</div>
			<div class="flex flex-wrap items-center gap-2">
				<button
					type="button"
					onclick={handleProceedWake}
					class="h-9 px-4 rounded-lg bg-[var(--color-btn-primary)] hover:bg-[var(--color-btn-primary-hover)] text-sm font-medium text-[var(--color-btn-primary-fg)] transition-colors duration-150 cursor-pointer active:scale-[0.98]"
				>
					Wake & load tables
				</button>
				<a
					href="/actions"
					class="h-9 px-4 rounded-lg border border-[var(--color-border)] bg-[var(--color-surface)] hover:bg-[var(--color-hover)] text-sm font-medium text-[var(--color-fg)] inline-flex items-center transition-colors duration-150"
				>
					Back to activity
				</a>
			</div>
		</div>
	{/if}

	{#if error}
		<div class="px-4 py-3 rounded-xl border border-[color-mix(in_srgb,var(--color-negative)_25%,transparent)] bg-[var(--color-negative-soft)] text-sm text-[var(--color-negative)]">
			{error}
		</div>
	{/if}

	{#if isLoading && tables.length === 0}
		<div class="rounded-xl bg-[var(--color-surface)] border border-[var(--color-border)] py-16 text-center text-sm text-[var(--color-fg-muted)]">
			Loading tables…
		</div>
	{:else if tables.length > 0}
		{#if tables.length > 6}
			<div class="relative max-w-xs">
				<Search
					size={15}
					strokeWidth={1.5}
					class="absolute left-3 top-1/2 -translate-y-1/2 text-[var(--color-fg-muted)] pointer-events-none"
				/>
				<input
					type="search"
					bind:value={tableFilter}
					placeholder="Filter tables"
					class="w-full h-9 pl-9 pr-3 rounded-lg border border-[var(--color-border)] bg-[var(--color-surface)] text-sm text-[var(--color-fg)] placeholder:text-[var(--color-fg-muted)] focus:outline-none focus:border-[var(--color-accent)]"
				/>
			</div>
		{/if}

		{#if filteredTables.length === 0}
			<div class="py-12 text-center text-sm text-[var(--color-fg-muted)]">
				No tables match "{tableFilter}"
			</div>
		{:else}
			<div class="grid grid-cols-1 md:grid-cols-2 lg:grid-cols-3 gap-4">
				{#each filteredTables as table (table.name)}
					{@const queryHref = `/database/query?sql=${encodeURIComponent(`SELECT * FROM ${table.name} LIMIT 50;`)}`}
					<div class="p-5 rounded-xl bg-[var(--color-surface)] border border-[var(--color-border)] hover:border-[var(--color-border-strong)] shadow-[var(--shadow-sm)] flex flex-col justify-between gap-4 transition-colors duration-150">
						<div class="space-y-2">
							<a
								href="/database/{table.name}"
								class="font-mono text-sm font-medium text-[var(--color-fg)] hover:text-[var(--color-accent)] transition-colors duration-150 block truncate"
							>
								{table.name}
							</a>
							<div class="text-xs text-[var(--color-fg-muted)] font-mono tabular-nums">
								{table.row_count < 0 ? '—' : `${table.row_count.toLocaleString()} rows`}
							</div>
						</div>

						<div class="pt-3 border-t border-[var(--color-border)] flex items-center justify-between text-xs">
							<a
								href="/database/{table.name}"
								class="font-medium text-[var(--color-fg)] hover:text-[var(--color-accent)] inline-flex items-center gap-1 transition-colors duration-150"
							>
								<span>Browse rows</span>
								<ArrowRight size={13} strokeWidth={1.5} />
							</a>

							{#if user?.role !== 'read-only'}
								<a
									href={queryHref}
									class="text-[var(--color-fg-secondary)] hover:text-[var(--color-fg)] transition-colors duration-150"
								>
									Query
								</a>
							{/if}
						</div>
					</div>
				{/each}
			</div>
		{/if}
	{/if}
</div>

<ServerInterlockModal
	open={showInterlock}
	actionTitle="Load SQLite tables"
	onProceed={handleProceedWake}
	onCancel={handleCancelWake}
/>
