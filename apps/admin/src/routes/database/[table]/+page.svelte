<script lang="ts">
	import { page } from '$app/state';
	import { goto } from '$app/navigation';
	import { onMount } from 'svelte';
	import Modal from '$lib/components/Modal.svelte';
	import {
		ArrowLeft,
		ArrowUp,
		ArrowDown,
		RefreshCw,
		Pencil,
		ChevronLeft,
		ChevronRight,
		Key
	} from 'lucide-svelte';

	interface ColumnInfo {
		name: string;
		type: string;
		primary_key: boolean;
		not_null: boolean;
	}

	interface TableData {
		columns: ColumnInfo[];
		rows: Record<string, unknown>[];
		total: number;
		limit: number;
		offset: number;
	}

	interface TableMeta {
		name: string;
		row_count: number;
	}

	const tableName = $derived(page.params.table ?? '');
	const user = $derived(page.data.user);

	let allTables = $state<TableMeta[]>([]);
	let data = $state<TableData | null>(null);
	let isLoading = $state<boolean>(true);
	let error = $state<string | null>(null);
	let limit = $state<number>(50);
	let offset = $state<number>(0);
	let sortBy = $state<string>('');
	let sortOrder = $state<'asc' | 'desc'>('asc');

	let editingRow = $state<Record<string, unknown> | null>(null);
	let editUpdates = $state<Record<string, string | number | boolean | null>>({});
	let isSaving = $state<boolean>(false);
	let saveError = $state<string | null>(null);

	const pkCols = $derived(data?.columns?.filter((c) => c.primary_key) || []);
	const hasCompositePk = $derived(pkCols.length > 1);
	const primaryKeyCol = $derived.by(() => {
		if (hasCompositePk) return null;
		if (pkCols.length === 1) return pkCols[0].name;
		if (data?.columns?.some((c) => c.name === 'id')) return 'id';
		return null;
	});

	const queryLink = $derived(
		`/database/query?sql=${encodeURIComponent(`SELECT * FROM ${tableName} LIMIT 50;`)}`
	);

	async function loadTableList() {
		try {
			const res = await fetch('/api/main-db/tables');
			if (res.ok) {
				const json = await res.json();
				allTables = json.tables || [];
			}
		} catch {
			// Table switcher stays minimal if list fetch fails
		}
	}

	async function loadTable(target = tableName) {
		if (!target) return;
		isLoading = true;
		error = null;
		try {
			const queryParams = new URLSearchParams({
				limit: limit.toString(),
				offset: offset.toString()
			});
			if (sortBy) {
				queryParams.set('sort_by', sortBy);
				queryParams.set('sort_order', sortOrder);
			}

			const res = await fetch(`/api/main-db/tables/${target}?${queryParams.toString()}`);
			if (res.ok) {
				data = await res.json();
			} else {
				const err = await res.json().catch(() => null);
				error = err?.error || `HTTP ${res.status}`;
			}
		} catch (err: unknown) {
			error = err instanceof Error ? err.message : 'Failed to load table';
		} finally {
			isLoading = false;
		}
	}

	let prevTable = '';
	$effect(() => {
		const current = tableName;
		if (current && current !== prevTable) {
			prevTable = current;
			offset = 0;
			sortBy = '';
			sortOrder = 'asc';
			data = null;
			loadTable(current);
		}
	});

	onMount(() => {
		loadTableList();
	});

	function handleSort(columnName: string) {
		if (sortBy === columnName) {
			sortOrder = sortOrder === 'asc' ? 'desc' : 'asc';
		} else {
			sortBy = columnName;
			sortOrder = 'asc';
		}
		offset = 0;
		loadTable();
	}

	function startEdit(row: Record<string, unknown>) {
		if (user?.role === 'read-only' || hasCompositePk || !primaryKeyCol) return;
		editingRow = row;
		const next: Record<string, string | number | boolean | null> = {};
		for (const [k, v] of Object.entries(row)) {
			next[k] = v === undefined ? null : (v as string | number | boolean | null);
		}
		editUpdates = next;
		saveError = null;
	}

	function cancelEdit() {
		editingRow = null;
		editUpdates = {};
		saveError = null;
	}

	async function saveEdit() {
		if (!editingRow || !data || !primaryKeyCol) return;
		isSaving = true;
		saveError = null;

		const pkCol = primaryKeyCol;
		const pkVal = editingRow[pkCol];

		const updates: Record<string, unknown> = {};
		for (const col of data.columns) {
			if (col.name === pkCol) continue;

			const originalVal = editingRow[col.name];
			const currentVal = editUpdates[col.name];

			if (
				originalVal === null &&
				(currentVal === '' || currentVal === null || currentVal === undefined)
			) {
				continue;
			}

			if (currentVal !== originalVal) {
				updates[col.name] = currentVal;
			}
		}

		if (Object.keys(updates).length === 0) {
			cancelEdit();
			isSaving = false;
			return;
		}

		try {
			const res = await fetch(`/api/main-db/tables/${tableName}/row`, {
				method: 'PUT',
				headers: { 'Content-Type': 'application/json' },
				body: JSON.stringify({
					primary_key_column: pkCol,
					primary_key_value: pkVal,
					updates
				})
			});

			if (res.ok) {
				cancelEdit();
				loadTable();
			} else {
				const err = await res.json().catch(() => null);
				saveError = err?.message || `HTTP ${res.status}`;
			}
		} catch (err: unknown) {
			saveError = err instanceof Error ? err.message : 'Failed to update row';
		} finally {
			isSaving = false;
		}
	}
</script>

<svelte:head>
	<title>{tableName} · Database · KPI Schedule Admin</title>
</svelte:head>

<div class="space-y-6 page-enter">
	<!-- Header -->
	<div class="flex flex-wrap items-end justify-between gap-4">
		<div class="space-y-2 min-w-0">
			<a
				href="/database"
				class="inline-flex items-center gap-1.5 text-sm text-[var(--color-fg-secondary)] hover:text-[var(--color-fg)] transition-colors duration-150"
			>
				<ArrowLeft size={15} strokeWidth={1.5} />
				<span>Database</span>
			</a>

			<div class="flex flex-wrap items-center gap-3">
				{#if allTables.length > 0}
					<select
						value={tableName}
						onchange={(e) => goto(`/database/${encodeURIComponent(e.currentTarget.value)}`)}
						aria-label="Switch database table"
						class="h-9 px-3 rounded-lg border border-[var(--color-border)] bg-[var(--color-surface)] font-mono text-sm font-medium text-[var(--color-fg)] focus:outline-none focus:border-[var(--color-accent)] cursor-pointer"
					>
						{#each allTables as tbl (tbl.name)}
							<option value={tbl.name}>{tbl.name}</option>
						{/each}
					</select>
				{:else}
					<h1 class="font-mono text-xl font-medium text-[var(--color-fg)]">{tableName}</h1>
				{/if}

				{#if data}
					<span class="font-mono text-xs text-[var(--color-fg-muted)] tabular-nums">
						{data.total.toLocaleString()} {data.total === 1 ? 'row' : 'rows'}
					</span>
				{/if}
			</div>
		</div>

		<div class="flex items-center gap-2">
			{#if user?.role !== 'read-only'}
				<a
					href={queryLink}
					class="h-9 px-3.5 rounded-lg border border-[var(--color-border)] bg-[var(--color-surface)] hover:bg-[var(--color-hover)] text-sm font-medium text-[var(--color-fg)] inline-flex items-center transition-colors duration-150"
				>
					Query
				</a>
			{/if}

			<select
				bind:value={limit}
				onchange={() => {
					offset = 0;
					loadTable();
				}}
				aria-label="Rows per page"
				class="h-9 px-3 rounded-lg border border-[var(--color-border)] bg-[var(--color-surface)] text-sm text-[var(--color-fg)] focus:outline-none focus:border-[var(--color-accent)] cursor-pointer"
			>
				<option value={25}>25 rows</option>
				<option value={50}>50 rows</option>
				<option value={100}>100 rows</option>
				<option value={200}>200 rows</option>
			</select>

			<button
				type="button"
				onclick={() => loadTable()}
				disabled={isLoading}
				aria-label="Refresh table"
				class="h-9 w-9 inline-flex items-center justify-center rounded-lg border border-[var(--color-border)] bg-[var(--color-surface)] hover:bg-[var(--color-hover)] text-[var(--color-fg)] transition-colors duration-150 cursor-pointer disabled:opacity-50"
			>
				<RefreshCw size={15} strokeWidth={1.5} class={isLoading ? 'animate-spin' : ''} />
			</button>
		</div>
	</div>

	{#if error}
		<div class="px-4 py-3 rounded-xl border border-[color-mix(in_srgb,var(--color-negative)_25%,transparent)] bg-[var(--color-negative-soft)] text-sm text-[var(--color-negative)]">
			{error}
		</div>
	{/if}

	<div class="rounded-xl bg-[var(--color-surface)] border border-[var(--color-border)] shadow-[var(--shadow-sm)] overflow-hidden">
		{#if isLoading && !data}
			<div class="py-16 text-center text-sm text-[var(--color-fg-muted)]">Loading rows…</div>
		{:else if data}
			<!-- svelte-ignore a11y_no_noninteractive_tabindex -->
			<div class="table-region" tabindex="0" role="region" aria-label="Rows for {tableName}">
				<table class="w-full text-left border-collapse">
					<thead>
						<tr class="border-b border-[var(--color-border)] bg-[var(--color-canvas)]/50 text-xs text-[var(--color-fg-muted)]">
							<th class="py-2.5 px-4 font-medium w-14 text-center">Edit</th>
							{#each data.columns as col (col.name)}
								<th class="py-2.5 px-4 font-medium whitespace-nowrap">
									<button
										type="button"
										onclick={() => handleSort(col.name)}
										class="inline-flex items-center gap-1.5 hover:text-[var(--color-fg)] transition-colors duration-150 cursor-pointer"
									>
										{#if col.primary_key}
											<Key size={13} strokeWidth={1.5} class="text-[var(--color-warning)]" />
										{/if}
										<span class="font-mono">{col.name}</span>
										{#if sortBy === col.name}
											{#if sortOrder === 'asc'}
												<ArrowUp size={13} strokeWidth={1.5} class="text-[var(--color-accent)]" />
											{:else}
												<ArrowDown size={13} strokeWidth={1.5} class="text-[var(--color-accent)]" />
											{/if}
										{/if}
										<span class="font-mono text-[11px] opacity-70">{col.type}</span>
									</button>
								</th>
							{/each}
						</tr>
					</thead>
					<tbody class="divide-y divide-[var(--color-border)] text-xs font-mono">
						{#if data.rows.length === 0}
							<tr>
								<td colspan={data.columns.length + 1} class="py-12 text-center font-sans text-sm text-[var(--color-fg-muted)]">
									Table has no rows
								</td>
							</tr>
						{:else}
							{#each data.rows as row, idx (idx)}
								<tr class="hover:bg-[var(--color-hover)]/60 transition-colors duration-150">
									<td class="py-2.5 px-4 text-center whitespace-nowrap">
										{#if user?.role !== 'read-only' && !hasCompositePk && primaryKeyCol}
											<button
												type="button"
												onclick={() => startEdit(row)}
												aria-label="Edit row"
												class="h-7 w-7 inline-flex items-center justify-center rounded-md border border-[var(--color-border)] bg-[var(--color-surface)] hover:bg-[var(--color-hover)] text-[var(--color-fg-secondary)] hover:text-[var(--color-fg)] transition-colors duration-150 cursor-pointer"
											>
												<Pencil size={13} strokeWidth={1.5} />
											</button>
										{:else}
											<span class="text-[var(--color-fg-muted)]">—</span>
										{/if}
									</td>
									{#each data.columns as col (col.name)}
										<td class="py-2.5 px-4 max-w-xs truncate text-[var(--color-fg)] tabular-nums">
											{#if row[col.name] === null || row[col.name] === undefined}
												<span class="text-[var(--color-fg-muted)]">NULL</span>
											{:else if typeof row[col.name] === 'boolean'}
												<span class={row[col.name] ? 'text-[var(--color-positive)]' : 'text-[var(--color-fg-muted)]'}>
													{row[col.name] ? 'true' : 'false'}
												</span>
											{:else}
												{row[col.name]}
											{/if}
										</td>
									{/each}
								</tr>
							{/each}
						{/if}
					</tbody>
				</table>
			</div>

			<div class="border-t border-[var(--color-border)] px-5 py-3 flex items-center justify-between text-xs text-[var(--color-fg-secondary)]">
				<span class="tabular-nums">
					{#if data.total === 0}
						0 rows
					{:else}
						{offset + 1}–{Math.min(offset + limit, data.total)} of {data.total.toLocaleString()}
					{/if}
				</span>

				<div class="flex items-center gap-1.5">
					<button
						type="button"
						aria-label="Previous page"
						onclick={() => {
							if (offset >= limit) {
								offset -= limit;
								loadTable();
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
							if (offset + limit < data!.total) {
								offset += limit;
								loadTable();
							}
						}}
						disabled={offset + limit >= data.total}
						class="h-8 w-8 inline-flex items-center justify-center rounded-lg border border-[var(--color-border)] bg-[var(--color-surface)] hover:bg-[var(--color-hover)] disabled:opacity-40 disabled:cursor-not-allowed transition-colors duration-150 cursor-pointer"
					>
						<ChevronRight size={15} strokeWidth={1.5} />
					</button>
				</div>
			</div>
		{/if}
	</div>
</div>

{#if editingRow && data}
	<Modal open={true} title="Edit row" description={tableName} onClose={cancelEdit}>
		{#if saveError}
			<div class="mb-4 px-3.5 py-2.5 rounded-lg bg-[var(--color-negative-soft)] text-xs text-[var(--color-negative)]">
				{saveError}
			</div>
		{/if}

		<div class="space-y-4">
			{#each data.columns as col (col.name)}
				<div class="space-y-1.5">
					<div class="flex items-center justify-between text-xs">
						<label for="col-{col.name}" class="font-mono font-medium text-[var(--color-fg)] inline-flex items-center gap-1.5">
							{#if col.primary_key}
								<Key size={12} strokeWidth={1.5} class="text-[var(--color-warning)]" />
							{/if}
							<span>{col.name}</span>
							{#if col.primary_key}
								<span class="font-sans font-normal text-[var(--color-fg-muted)]">(PK)</span>
							{/if}
						</label>
						<span class="font-mono text-[11px] text-[var(--color-fg-muted)]">{col.type}</span>
					</div>

					{#if col.primary_key}
						<input
							id="col-{col.name}"
							type="text"
							value={editingRow[col.name]}
							disabled
							class="w-full h-9 px-3 rounded-lg border border-[var(--color-border)] bg-[var(--color-raised)] font-mono text-xs text-[var(--color-fg-muted)] cursor-not-allowed"
						/>
					{:else}
						<input
							id="col-{col.name}"
							type="text"
							bind:value={editUpdates[col.name]}
							class="w-full h-9 px-3 rounded-lg border border-[var(--color-border)] bg-[var(--color-canvas)] font-mono text-xs text-[var(--color-fg)] focus:outline-none focus:border-[var(--color-accent)]"
						/>
					{/if}
				</div>
			{/each}
		</div>

		{#snippet footer()}
			<button
				type="button"
				onclick={cancelEdit}
				disabled={isSaving}
				class="h-9 px-4 rounded-lg border border-[var(--color-border)] bg-[var(--color-surface)] hover:bg-[var(--color-hover)] text-sm font-medium text-[var(--color-fg)] transition-colors duration-150 cursor-pointer disabled:opacity-50"
			>
				Cancel
			</button>
			<button
				type="button"
				onclick={saveEdit}
				disabled={isSaving}
				class="h-9 px-4 rounded-lg bg-[var(--color-btn-primary)] hover:bg-[var(--color-btn-primary-hover)] text-sm font-medium text-[var(--color-btn-primary-fg)] transition-colors duration-150 cursor-pointer disabled:opacity-50 active:scale-[0.98]"
			>
				{isSaving ? 'Saving…' : 'Save'}
			</button>
		{/snippet}
	</Modal>
{/if}
