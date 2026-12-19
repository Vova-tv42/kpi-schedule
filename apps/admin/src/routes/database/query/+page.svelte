<script lang="ts">
	import { onMount } from 'svelte';
	import { page } from '$app/state';
	import { serverStatus } from '$lib/server-status-store.svelte';
	import DatabaseHeader from '$lib/components/DatabaseHeader.svelte';
	import ServerInterlockModal from '$lib/components/ServerInterlockModal.svelte';
	import { Play, Download, ChevronLeft, ChevronRight } from 'lucide-svelte';

	const user = $derived(page.data.user);

	let query = $state<string>('SELECT * FROM users LIMIT 10;');
	let lastExecutedQuery = $state<string>('');
	let isExecuting = $state<boolean>(false);
	let error = $state<string | null>(null);
	let result = $state<{
		columns?: string[];
		rows?: Record<string, unknown>[];
		rows_affected?: number;
		duration_ms?: number;
		truncated?: boolean;
	} | null>(null);

	let showInterlock = $state<boolean>(false);

	const limitOffsetRegex = /\bLIMIT\s+(\d+)(?:\s+OFFSET\s+(\d+))?\s*;?\s*$/i;

	const presets = [
		{ label: 'Users count', sql: 'SELECT COUNT(*) AS total_users FROM users;' },
		{ label: 'Recent users', sql: 'SELECT * FROM users ORDER BY created_at DESC LIMIT 10;' },
		{ label: 'Bot groups', sql: 'SELECT * FROM bot_groups ORDER BY created_at DESC;' },
		{ label: 'Campus cache', sql: 'SELECT key, fetched_at FROM campus_cache ORDER BY fetched_at DESC LIMIT 10;' }
	];

	const paginationInfo = $derived.by(() => {
		if (!result?.columns || !result?.rows) return null;
		const match = lastExecutedQuery.match(limitOffsetRegex);
		const limit = match ? parseInt(match[1], 10) : 1000;
		const offset = match && match[2] ? parseInt(match[2], 10) : 0;
		const hasNext = !!result.truncated || result.rows.length === limit;
		const hasPrev = offset > 0;
		const pageNum = Math.floor(offset / limit) + 1;
		return { limit, offset, hasNext, hasPrev, page: pageNum, hasExplicitLimit: !!match };
	});

	onMount(() => {
		const initialSql = page.url.searchParams.get('sql');
		if (initialSql && initialSql.trim()) {
			query = initialSql.trim();
		}
	});

	function goToNextPage() {
		if (!paginationInfo || isExecuting) return;
		const { limit, offset, hasExplicitLimit } = paginationInfo;
		const nextOffset = offset + limit;
		if (hasExplicitLimit) {
			query = lastExecutedQuery.replace(limitOffsetRegex, `LIMIT ${limit} OFFSET ${nextOffset};`);
		} else {
			query = `${lastExecutedQuery.replace(/;\s*$/, '')}\nLIMIT ${limit} OFFSET ${nextOffset};`;
		}
		execute();
	}

	function goToPrevPage() {
		if (!paginationInfo || isExecuting || paginationInfo.offset <= 0) return;
		const { limit, offset } = paginationInfo;
		const prevOffset = Math.max(0, offset - limit);
		if (prevOffset === 0 && !paginationInfo.hasExplicitLimit) {
			const clean = lastExecutedQuery.replace(limitOffsetRegex, '').trim();
			query = clean.endsWith(';') ? clean : `${clean};`;
		} else {
			query = lastExecutedQuery.replace(limitOffsetRegex, `LIMIT ${limit} OFFSET ${prevOffset};`);
		}
		execute();
	}

	function runQuery() {
		if (!query.trim() || user?.role === 'read-only') return;
		if (serverStatus.data.status === 'sleeping') {
			showInterlock = true;
			return;
		}
		execute();
	}

	async function execute() {
		isExecuting = true;
		error = null;
		result = null;
		lastExecutedQuery = query.trim();

		try {
			const res = await fetch('/api/main-db/query', {
				method: 'POST',
				headers: { 'Content-Type': 'application/json' },
				body: JSON.stringify({ query: query.trim() })
			});

			const data = await res.json();
			if (res.ok) {
				result = data;
				serverStatus.checkStatus();
			} else {
				error = data?.message || data?.error || `HTTP ${res.status}`;
			}
		} catch (err: unknown) {
			error = err instanceof Error ? err.message : 'Network error';
		} finally {
			isExecuting = false;
		}
	}

	function handleKeyDown(e: KeyboardEvent) {
		if ((e.ctrlKey || e.metaKey) && e.key === 'Enter') {
			e.preventDefault();
			runQuery();
		}
	}

	function exportJSON() {
		if (!result?.rows) return;
		const dataStr =
			'data:text/json;charset=utf-8,' + encodeURIComponent(JSON.stringify(result.rows, null, 2));
		const a = document.createElement('a');
		a.setAttribute('href', dataStr);
		a.setAttribute('download', `query_result_${Date.now()}.json`);
		document.body.appendChild(a);
		a.click();
		a.remove();
	}
</script>

<svelte:head>
	<title>SQL console · Database · KPI Schedule Admin</title>
</svelte:head>

<div class="space-y-6 page-enter">
	<DatabaseHeader activeTab="query" {user} />

	{#if user?.role === 'read-only'}
		<div class="rounded-xl bg-[var(--color-surface)] border border-[var(--color-border)] p-6 max-w-lg space-y-1">
			<h2 class="text-base font-medium text-[var(--color-fg)]">Read-only access</h2>
			<p class="text-sm text-[var(--color-fg-secondary)]">
				Running SQL queries requires read-write permissions.
			</p>
		</div>
	{:else}
		<!-- Editor card -->
		<div class="rounded-xl bg-[var(--color-surface)] border border-[var(--color-border)] shadow-[var(--shadow-sm)] p-5 space-y-4">
			<div class="flex flex-wrap items-center justify-between gap-2">
				<div class="flex flex-wrap items-center gap-1.5">
					{#each presets as p (p.label)}
						<button
							type="button"
							onclick={() => (query = p.sql)}
							class="h-7 px-2.5 rounded-md border border-[var(--color-border)] bg-[var(--color-raised)] hover:bg-[var(--color-hover)] text-xs font-medium text-[var(--color-fg-secondary)] hover:text-[var(--color-fg)] transition-colors duration-150 cursor-pointer"
						>
							{p.label}
						</button>
					{/each}
				</div>

				<button
					type="button"
					onclick={() => (query = '')}
					class="h-7 px-2.5 rounded-md text-xs text-[var(--color-fg-muted)] hover:text-[var(--color-fg)] hover:bg-[var(--color-hover)] transition-colors duration-150 cursor-pointer"
				>
					Clear
				</button>
			</div>

			<textarea
				bind:value={query}
				onkeydown={handleKeyDown}
				rows="5"
				spellcheck="false"
				placeholder="SELECT * FROM users LIMIT 10;"
				aria-label="SQL query"
				class="w-full p-3.5 rounded-lg border border-[var(--color-border)] bg-[var(--color-canvas)] font-mono text-sm text-[var(--color-fg)] placeholder:text-[var(--color-fg-muted)] focus:outline-none focus:border-[var(--color-accent)] resize-y leading-relaxed"
			></textarea>

			<div class="flex items-center justify-between gap-3">
				<div class="hidden sm:flex items-center gap-1.5 text-xs text-[var(--color-fg-muted)]">
					<kbd class="px-1.5 py-0.5 rounded bg-[var(--color-raised)] border border-[var(--color-border)] font-mono text-[11px] text-[var(--color-fg-secondary)]">Ctrl</kbd>
					<span>+</span>
					<kbd class="px-1.5 py-0.5 rounded bg-[var(--color-raised)] border border-[var(--color-border)] font-mono text-[11px] text-[var(--color-fg-secondary)]">Enter</kbd>
					<span>to run</span>
				</div>

				<button
					type="button"
					onclick={runQuery}
					disabled={isExecuting || !query.trim()}
					class="h-9 px-4 rounded-lg bg-[var(--color-btn-primary)] hover:bg-[var(--color-btn-primary-hover)] text-sm font-medium text-[var(--color-btn-primary-fg)] inline-flex items-center gap-2 transition-colors duration-150 cursor-pointer disabled:opacity-40 disabled:cursor-not-allowed active:scale-[0.98]"
				>
					<Play size={14} strokeWidth={1.5} />
					<span>{isExecuting ? 'Running…' : 'Run query'}</span>
				</button>
			</div>
		</div>

		{#if error}
			<div class="px-4 py-3 rounded-xl border border-[color-mix(in_srgb,var(--color-negative)_25%,transparent)] bg-[var(--color-negative-soft)] text-sm font-mono text-[var(--color-negative)]">
				{error}
			</div>
		{/if}

		{#if result}
			<div class="rounded-xl bg-[var(--color-surface)] border border-[var(--color-border)] shadow-[var(--shadow-sm)] overflow-hidden">
				<div class="px-5 py-3 border-b border-[var(--color-border)] bg-[var(--color-canvas)]/50 flex flex-wrap items-center justify-between gap-3 text-xs">
					<div class="flex items-center gap-4 text-[var(--color-fg-secondary)] tabular-nums">
						<span>
							<span class="font-medium text-[var(--color-fg)]">
								{result.rows ? result.rows.length.toLocaleString() : (result.rows_affected ?? 0).toLocaleString()}
							</span>
							{result.rows ? 'rows' : 'affected'}
						</span>
						{#if result.duration_ms !== undefined}
							<span class="font-mono text-[var(--color-fg-muted)]">{result.duration_ms} ms</span>
						{/if}
					</div>

					{#if result.rows && result.rows.length > 0}
						<button
							type="button"
							onclick={exportJSON}
							class="h-7 px-2.5 rounded-md border border-[var(--color-border)] bg-[var(--color-surface)] hover:bg-[var(--color-hover)] text-xs font-medium text-[var(--color-fg)] inline-flex items-center gap-1.5 transition-colors duration-150 cursor-pointer"
						>
							<Download size={13} strokeWidth={1.5} />
							<span>Export JSON</span>
						</button>
					{/if}
				</div>

				{#if result.truncated}
					<div class="mx-5 my-3 px-3.5 py-2.5 rounded-lg bg-[var(--color-warning-soft)] text-xs text-[var(--color-warning)] flex flex-wrap items-center justify-between gap-2">
						<span>Results capped at 1,000 rows.</span>
						{#if paginationInfo?.hasNext}
							<button
								type="button"
								onclick={goToNextPage}
								disabled={isExecuting}
								class="font-medium underline cursor-pointer"
							>
								Load next page
							</button>
						{/if}
					</div>
				{/if}

				{#if result.columns && result.rows}
					<!-- svelte-ignore a11y_no_noninteractive_tabindex -->
					<div class="table-region" tabindex="0" role="region" aria-label="Query results">
						<table class="w-full text-left border-collapse">
							<thead>
								<tr class="border-b border-[var(--color-border)] bg-[var(--color-canvas)]/40 text-xs font-mono text-[var(--color-fg-muted)]">
									{#each result.columns as col (col)}
										<th class="py-2.5 px-4 font-medium whitespace-nowrap">{col}</th>
									{/each}
								</tr>
							</thead>
							<tbody class="divide-y divide-[var(--color-border)] text-xs font-mono">
								{#if result.rows.length === 0}
									<tr>
										<td colspan={result.columns.length} class="py-10 text-center font-sans text-sm text-[var(--color-fg-muted)]">
											Zero rows returned
										</td>
									</tr>
								{:else}
									{#each result.rows as row, idx (idx)}
										<tr class="hover:bg-[var(--color-hover)]/60 transition-colors duration-150">
											{#each result.columns as col (col)}
												<td class="py-2 px-4 max-w-sm truncate text-[var(--color-fg)] tabular-nums">
													{#if row[col] === null || row[col] === undefined}
														<span class="text-[var(--color-fg-muted)]">NULL</span>
													{:else}
														{String(row[col])}
													{/if}
												</td>
											{/each}
										</tr>
									{/each}
								{/if}
							</tbody>
						</table>
					</div>

					{#if paginationInfo && (paginationInfo.hasPrev || paginationInfo.hasNext)}
						<div class="border-t border-[var(--color-border)] px-5 py-3 flex items-center justify-between text-xs text-[var(--color-fg-secondary)]">
							<span class="tabular-nums">
								Page {paginationInfo.page} · {paginationInfo.offset + 1}–{paginationInfo.offset + (result.rows?.length || 0)}
							</span>
							<div class="flex items-center gap-1.5">
								<button
									type="button"
									aria-label="Previous page"
									onclick={goToPrevPage}
									disabled={!paginationInfo.hasPrev || isExecuting}
									class="h-8 w-8 inline-flex items-center justify-center rounded-lg border border-[var(--color-border)] bg-[var(--color-surface)] hover:bg-[var(--color-hover)] disabled:opacity-40 disabled:cursor-not-allowed transition-colors duration-150 cursor-pointer"
								>
									<ChevronLeft size={15} strokeWidth={1.5} />
								</button>
								<button
									type="button"
									aria-label="Next page"
									onclick={goToNextPage}
									disabled={!paginationInfo.hasNext || isExecuting}
									class="h-8 w-8 inline-flex items-center justify-center rounded-lg border border-[var(--color-border)] bg-[var(--color-surface)] hover:bg-[var(--color-hover)] disabled:opacity-40 disabled:cursor-not-allowed transition-colors duration-150 cursor-pointer"
								>
									<ChevronRight size={15} strokeWidth={1.5} />
								</button>
							</div>
						</div>
					{/if}
				{:else}
					<div class="px-5 py-8 text-center text-sm text-[var(--color-fg-secondary)] tabular-nums">
						Rows affected: <span class="font-mono font-medium text-[var(--color-fg)]">{result.rows_affected}</span>
					</div>
				{/if}
			</div>
		{/if}
	{/if}
</div>

<ServerInterlockModal
	open={showInterlock}
	actionTitle="Run SQL query"
	onProceed={() => {
		showInterlock = false;
		execute();
	}}
	onCancel={() => {
		showInterlock = false;
	}}
/>
