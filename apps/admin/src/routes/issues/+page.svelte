<script lang="ts">
	import { onMount } from 'svelte';
	import Badge from '$lib/components/Badge.svelte';
	import {
		RefreshCw,
		Search,
		MessageSquare,
		MessageSquareOff,
		ChevronLeft,
		ChevronRight
	} from 'lucide-svelte';
	import { page } from '$app/state';
	import {
		ISSUE_STATUSES,
		ISSUE_TYPES,
		statusLabel,
		statusVariant,
		typeLabel,
		reporterLabel,
		formatIssueDate,
		threadStarted,
		type Issue
	} from '$lib/issues';

	const user = $derived(page.data.user);
	const PAGE_SIZE = 25;

	let issues = $state<Issue[]>([]);
	let statusCounts = $state<Record<string, number>>({});
	let total = $state<number>(0);
	let offset = $state<number>(0);
	let isLoading = $state<boolean>(true);
	let error = $state<string | null>(null);

	let statusFilter = $state<string>('');
	let typeFilter = $state<string>('');
	let search = $state<string>('');
	let appliedSearch = $state<string>('');

	const allCount = $derived(Object.values(statusCounts).reduce((sum, n) => sum + n, 0));

	async function loadIssues() {
		isLoading = true;
		error = null;
		try {
			const params = new URLSearchParams({
				limit: String(PAGE_SIZE),
				offset: String(offset)
			});
			if (statusFilter) params.set('status', statusFilter);
			if (typeFilter) params.set('type', typeFilter);
			if (appliedSearch) params.set('q', appliedSearch);

			const res = await fetch(`/api/issues?${params.toString()}`);
			const data = await res.json().catch(() => null);

			if (res.ok) {
				issues = data?.issues || [];
				total = data?.total ?? 0;
				statusCounts = data?.status_counts || {};
			} else {
				error = data?.message || data?.error || `HTTP ${res.status}`;
			}
		} catch (err: unknown) {
			error = err instanceof Error ? err.message : 'Failed to load issues';
		} finally {
			isLoading = false;
		}
	}

	function applyFilter(next: { status?: string; type?: string }) {
		if (next.status !== undefined) statusFilter = next.status;
		if (next.type !== undefined) typeFilter = next.type;
		offset = 0;
		loadIssues();
	}

	function applySearch(event: SubmitEvent) {
		event.preventDefault();
		appliedSearch = search.trim();
		offset = 0;
		loadIssues();
	}

	function changePage(delta: number) {
		const next = offset + delta * PAGE_SIZE;
		if (next < 0 || next >= total) return;
		offset = next;
		loadIssues();
	}

	onMount(() => {
		loadIssues();
	});
</script>

<svelte:head>
	<title>Issues · KPI Schedule Admin</title>
</svelte:head>

<div class="space-y-6 page-enter">
	<!-- Header -->
	<div class="flex flex-wrap items-center justify-between gap-4">
		<div class="flex items-center gap-3">
			<h1 class="text-2xl font-medium text-[var(--color-fg)] tracking-[-0.015em]">Issues</h1>
			{#if user?.role === 'read-only'}
				<Badge variant="amber">Read only</Badge>
			{/if}
		</div>

		<button
			type="button"
			onclick={loadIssues}
			disabled={isLoading}
			class="h-9 px-3.5 rounded-lg border border-[var(--color-border)] bg-[var(--color-surface)] hover:bg-[var(--color-hover)] text-sm font-medium text-[var(--color-fg)] inline-flex items-center gap-2 transition-colors duration-150 cursor-pointer disabled:opacity-50"
		>
			<RefreshCw size={15} strokeWidth={1.5} class={isLoading ? 'animate-spin' : ''} />
			<span>Refresh</span>
		</button>
	</div>

	{#if error}
		<div class="px-4 py-3 rounded-xl border border-[color-mix(in_srgb,var(--color-negative)_25%,transparent)] bg-[var(--color-negative-soft)] text-sm text-[var(--color-negative)]">
			{error}
		</div>
	{/if}

	<!-- Unified queue card -->
	<div class="rounded-xl bg-[var(--color-surface)] border border-[var(--color-border)] shadow-[var(--shadow-sm)] overflow-hidden">
		<!-- Status filter tabs (non-shifting dimensions) -->
		<div class="px-5 border-b border-[var(--color-border)] flex items-center gap-5 overflow-x-auto">
			<button
				type="button"
				onclick={() => applyFilter({ status: '' })}
				aria-pressed={statusFilter === ''}
				class="relative py-3 text-sm font-medium whitespace-nowrap shrink-0 inline-flex items-center gap-1.5 transition-colors duration-150 cursor-pointer {statusFilter === ''
					? 'text-[var(--color-fg)]'
					: 'text-[var(--color-fg-secondary)] hover:text-[var(--color-fg)]'}"
			>
				<span>All</span>
				<span class="font-mono text-xs text-[var(--color-fg-muted)] tabular-nums">{allCount}</span>
				{#if statusFilter === ''}
					<span class="absolute inset-x-0 bottom-0 h-[2px] bg-[var(--color-accent)]"></span>
				{/if}
			</button>

			{#each ISSUE_STATUSES as status (status.value)}
				<button
					type="button"
					onclick={() => applyFilter({ status: status.value })}
					aria-pressed={statusFilter === status.value}
					class="relative py-3 text-sm font-medium whitespace-nowrap shrink-0 inline-flex items-center gap-1.5 transition-colors duration-150 cursor-pointer {statusFilter === status.value
						? 'text-[var(--color-fg)]'
						: 'text-[var(--color-fg-secondary)] hover:text-[var(--color-fg)]'}"
				>
					<span>{status.label}</span>
					<span class="font-mono text-xs text-[var(--color-fg-muted)] tabular-nums">
						{statusCounts[status.value] ?? 0}
					</span>
					{#if statusFilter === status.value}
						<span class="absolute inset-x-0 bottom-0 h-[2px] bg-[var(--color-accent)]"></span>
					{/if}
				</button>
			{/each}
		</div>

		<!-- Type filter & search -->
		<form
			onsubmit={applySearch}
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
					bind:value={search}
					placeholder="Search issues"
					class="w-full h-9 pl-9 pr-3 rounded-lg border border-[var(--color-border)] bg-[var(--color-surface)] text-sm text-[var(--color-fg)] placeholder:text-[var(--color-fg-muted)] focus:outline-none focus:border-[var(--color-accent)]"
				/>
			</div>

			<div class="flex items-center gap-2">
				<select
					value={typeFilter}
					onchange={(e) => applyFilter({ type: e.currentTarget.value })}
					aria-label="Filter by issue type"
					class="h-9 px-3 rounded-lg border border-[var(--color-border)] bg-[var(--color-surface)] text-sm text-[var(--color-fg)] focus:outline-none focus:border-[var(--color-accent)] cursor-pointer"
				>
					<option value="">All types</option>
					{#each ISSUE_TYPES as type (type.value)}
						<option value={type.value}>{type.label}</option>
					{/each}
				</select>

				<button
					type="submit"
					class="h-9 px-3.5 rounded-lg border border-[var(--color-border)] bg-[var(--color-surface)] hover:bg-[var(--color-hover)] text-sm font-medium text-[var(--color-fg)] transition-colors duration-150 cursor-pointer shrink-0"
				>
					Search
				</button>
			</div>
		</form>

		<!-- Queue table -->
		<!-- svelte-ignore a11y_no_noninteractive_tabindex -->
		<div class="table-region" tabindex="0" role="region" aria-label="Issue queue">
			<table class="w-full text-left border-collapse">
				<thead>
					<tr class="border-b border-[var(--color-border)] bg-[var(--color-canvas)]/40 text-xs text-[var(--color-fg-muted)]">
						<th class="py-2.5 px-5 font-medium w-16">#</th>
						<th class="py-2.5 px-4 font-medium">Title</th>
						<th class="py-2.5 px-4 font-medium whitespace-nowrap">Type</th>
						<th class="py-2.5 px-4 font-medium whitespace-nowrap">Reporter</th>
						<th class="py-2.5 px-4 font-medium whitespace-nowrap">Status</th>
						<th class="py-2.5 px-4 font-medium whitespace-nowrap">Thread</th>
						<th class="py-2.5 px-5 font-medium text-right whitespace-nowrap">Filed</th>
					</tr>
				</thead>
				<tbody class="divide-y divide-[var(--color-border)] text-sm">
					{#if isLoading && issues.length === 0}
						<tr>
							<td colspan="7" class="py-12 text-center text-sm text-[var(--color-fg-muted)]">
								Loading issues…
							</td>
						</tr>
					{:else if issues.length === 0}
						<tr>
							<td colspan="7" class="py-12 text-center text-sm text-[var(--color-fg-muted)]">
								No issues match this filter
							</td>
						</tr>
					{:else}
						{#each issues as issue (issue.id)}
							<tr class="hover:bg-[var(--color-hover)]/60 transition-colors duration-150">
								<td class="py-3 px-5 font-mono text-xs text-[var(--color-fg-muted)] tabular-nums whitespace-nowrap">
									<a href="/issues/{issue.id}" class="block">#{issue.number}</a>
								</td>
								<td class="py-3 px-4 max-w-md font-medium text-[var(--color-fg)]">
									<a href="/issues/{issue.id}" class="block truncate hover:underline">{issue.title}</a>
								</td>
								<td class="py-3 px-4 text-xs text-[var(--color-fg-secondary)] whitespace-nowrap">
									<a href="/issues/{issue.id}" class="block">{typeLabel(issue.type)}</a>
								</td>
								<td class="py-3 px-4 font-mono text-xs text-[var(--color-fg-secondary)] whitespace-nowrap">
									<a href="/issues/{issue.id}" class="block">{reporterLabel(issue)}</a>
								</td>
								<td class="py-3 px-4 whitespace-nowrap">
									<a href="/issues/{issue.id}" class="block">
										<Badge variant={statusVariant(issue.status)} dot>{statusLabel(issue.status)}</Badge>
									</a>
								</td>
								<td class="py-3 px-4 text-xs text-[var(--color-fg-muted)] whitespace-nowrap">
									<a
										href="/issues/{issue.id}"
										class="inline-flex items-center gap-1.5"
										title={issue.thread_state === 'closed' ? 'Discussion closed' : undefined}
									>
										{#if issue.thread_state === 'closed'}
											<MessageSquareOff size={14} strokeWidth={1.5} />
											<span class="font-mono tabular-nums">{issue.comment_count}</span>
										{:else if threadStarted(issue.thread_state)}
											<MessageSquare size={14} strokeWidth={1.5} class="text-[var(--color-info)]" />
											<span class="font-mono tabular-nums text-[var(--color-fg-secondary)]">
												{issue.comment_count}
											</span>
										{:else}
											<span>—</span>
										{/if}
									</a>
								</td>
								<td class="py-3 px-5 font-mono text-xs text-right text-[var(--color-fg-muted)] tabular-nums whitespace-nowrap">
									<a href="/issues/{issue.id}" class="block">{formatIssueDate(issue.created_at)}</a>
								</td>
							</tr>
						{/each}
					{/if}
				</tbody>
			</table>
		</div>

		{#if total > PAGE_SIZE}
			<div class="border-t border-[var(--color-border)] px-5 py-3 flex items-center justify-between text-xs text-[var(--color-fg-secondary)]">
				<span class="tabular-nums">
					{offset + 1}–{Math.min(offset + PAGE_SIZE, total)} of {total}
				</span>
				<div class="flex items-center gap-1.5">
					<button
						type="button"
						aria-label="Previous page"
						onclick={() => changePage(-1)}
						disabled={offset === 0}
						class="h-8 w-8 inline-flex items-center justify-center rounded-lg border border-[var(--color-border)] bg-[var(--color-surface)] hover:bg-[var(--color-hover)] disabled:opacity-40 disabled:cursor-not-allowed transition-colors duration-150 cursor-pointer"
					>
						<ChevronLeft size={15} strokeWidth={1.5} />
					</button>
					<button
						type="button"
						aria-label="Next page"
						onclick={() => changePage(1)}
						disabled={offset + PAGE_SIZE >= total}
						class="h-8 w-8 inline-flex items-center justify-center rounded-lg border border-[var(--color-border)] bg-[var(--color-surface)] hover:bg-[var(--color-hover)] disabled:opacity-40 disabled:cursor-not-allowed transition-colors duration-150 cursor-pointer"
					>
						<ChevronRight size={15} strokeWidth={1.5} />
					</button>
				</div>
			</div>
		{/if}
	</div>
</div>
