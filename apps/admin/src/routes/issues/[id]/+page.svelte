<script lang="ts">
	import { onMount } from 'svelte';
	import { page } from '$app/state';
	import { goto } from '$app/navigation';
	import Badge from '$lib/components/Badge.svelte';
	import Modal from '$lib/components/Modal.svelte';
	import { ArrowLeft, RefreshCw, Lock, LockOpen, Trash2, Send } from 'lucide-svelte';
	import {
		ISSUE_STATUSES,
		statusLabel,
		statusVariant,
		typeLabel,
		reporterLabel,
		formatIssueDate,
		threadStarted,
		type Issue,
		type IssueComment
	} from '$lib/issues';

	const issueId = $derived(page.params.id);
	const user = $derived(page.data.user);
	const canWrite = $derived(user?.role !== 'read-only');
	const COMMENT_MAX_LEN = 3000;

	let issue = $state<Issue | null>(null);
	let comments = $state<IssueComment[]>([]);
	let isLoading = $state<boolean>(true);
	let error = $state<string | null>(null);

	let selectedStatus = $state<string>('');
	let statusNote = $state<string>('');
	let isSavingStatus = $state<boolean>(false);
	let statusError = $state<string | null>(null);

	let commentBody = $state<string>('');
	let isPosting = $state<boolean>(false);
	let commentError = $state<string | null>(null);

	let isUpdatingThread = $state<boolean>(false);
	let threadError = $state<string | null>(null);

	let deleteModalOpen = $state<boolean>(false);
	let isDeleting = $state<boolean>(false);
	let deleteError = $state<string | null>(null);

	const statusDirty = $derived(!!issue && selectedStatus !== issue.status);
	const threadIsClosed = $derived(issue?.thread_state === 'closed');
	const hasThread = $derived(!!issue && threadStarted(issue.thread_state));

	async function loadIssue() {
		isLoading = true;
		error = null;
		try {
			const res = await fetch(`/api/issues/${issueId}`);
			const data = await res.json().catch(() => null);

			if (res.ok) {
				issue = data?.issue ?? null;
				comments = data?.comments || [];
				selectedStatus = issue?.status ?? '';
				statusNote = '';
			} else {
				error = data?.message || data?.error || `HTTP ${res.status}`;
			}
		} catch (err: unknown) {
			error = err instanceof Error ? err.message : 'Failed to load issue';
		} finally {
			isLoading = false;
		}
	}

	async function saveStatus() {
		if (!issue || !statusDirty) return;

		isSavingStatus = true;
		statusError = null;
		try {
			const res = await fetch(`/api/issues/${issueId}`, {
				method: 'PATCH',
				headers: { 'Content-Type': 'application/json' },
				body: JSON.stringify({ status: selectedStatus, note: statusNote.trim() })
			});
			const data = await res.json().catch(() => null);

			if (res.ok) {
				await loadIssue();
			} else {
				statusError = data?.message || data?.error || `HTTP ${res.status}`;
			}
		} catch (err: unknown) {
			statusError = err instanceof Error ? err.message : 'Failed to update status';
		} finally {
			isSavingStatus = false;
		}
	}

	async function setThreadState(state: 'open' | 'closed') {
		isUpdatingThread = true;
		threadError = null;
		try {
			const res = await fetch(`/api/issues/${issueId}/thread`, {
				method: 'PATCH',
				headers: { 'Content-Type': 'application/json' },
				body: JSON.stringify({ state })
			});
			const data = await res.json().catch(() => null);

			if (res.ok) {
				await loadIssue();
			} else {
				threadError = data?.message || data?.error || `HTTP ${res.status}`;
			}
		} catch (err: unknown) {
			threadError = err instanceof Error ? err.message : 'Failed to update discussion';
		} finally {
			isUpdatingThread = false;
		}
	}

	async function deleteIssue() {
		isDeleting = true;
		deleteError = null;
		try {
			const res = await fetch(`/api/issues/${issueId}`, { method: 'DELETE' });
			if (res.ok) {
				deleteModalOpen = false;
				await goto('/issues');
				return;
			}
			const data = await res.json().catch(() => null);
			deleteError = data?.message || data?.error || `HTTP ${res.status}`;
		} catch (err: unknown) {
			deleteError = err instanceof Error ? err.message : 'Failed to delete issue';
		} finally {
			isDeleting = false;
		}
	}

	async function postComment() {
		const body = commentBody.trim();
		if (!body) return;

		isPosting = true;
		commentError = null;
		try {
			const res = await fetch(`/api/issues/${issueId}`, {
				method: 'POST',
				headers: { 'Content-Type': 'application/json' },
				body: JSON.stringify({ body })
			});
			const data = await res.json().catch(() => null);

			if (res.ok) {
				commentBody = '';
				await loadIssue();
			} else {
				commentError = data?.message || data?.error || `HTTP ${res.status}`;
			}
		} catch (err: unknown) {
			commentError = err instanceof Error ? err.message : 'Failed to send reply';
		} finally {
			isPosting = false;
		}
	}

	onMount(() => {
		loadIssue();
	});
</script>

<svelte:head>
	<title>{issue ? `#${issue.number} · ${issue.title}` : 'Issue'} · KPI Schedule Admin</title>
</svelte:head>

<div class="space-y-6 page-enter">
	<!-- Header -->
	<div class="flex flex-wrap items-start justify-between gap-4">
		<div class="space-y-2 min-w-0">
			<a
				href="/issues"
				class="inline-flex items-center gap-1.5 text-sm text-[var(--color-fg-secondary)] hover:text-[var(--color-fg)] transition-colors duration-150"
			>
				<ArrowLeft size={15} strokeWidth={1.5} />
				<span>Issues</span>
			</a>
			<h1 class="text-xl sm:text-2xl font-medium text-[var(--color-fg)] tracking-[-0.015em] break-words">
				{#if issue}
					<span class="font-mono text-[var(--color-fg-muted)] tabular-nums mr-2">#{issue.number}</span>{issue.title}
				{:else}
					Issue
				{/if}
			</h1>
		</div>

		<button
			type="button"
			onclick={loadIssue}
			disabled={isLoading}
			class="h-9 px-3.5 rounded-lg border border-[var(--color-border)] bg-[var(--color-surface)] hover:bg-[var(--color-hover)] text-sm font-medium text-[var(--color-fg)] inline-flex items-center gap-2 transition-colors duration-150 cursor-pointer disabled:opacity-50 shrink-0"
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

	{#if issue}
		<div class="grid grid-cols-1 lg:grid-cols-3 gap-6 items-start">
			<!-- Left column: description + discussion -->
			<div class="lg:col-span-2 space-y-6 min-w-0">
				<!-- Description -->
				<section class="rounded-xl bg-[var(--color-surface)] border border-[var(--color-border)] shadow-[var(--shadow-sm)] p-6 space-y-4">
					<div class="text-sm text-[var(--color-fg)] leading-relaxed whitespace-pre-wrap break-words">
						{issue.body}
					</div>

					{#if issue.status_note}
						<div class="pl-4 py-1 border-l-2 border-[var(--color-accent)] space-y-1">
							<div class="text-xs text-[var(--color-fg-muted)]">Status note</div>
							<div class="text-sm text-[var(--color-fg)] whitespace-pre-wrap break-words">
								{issue.status_note}
							</div>
						</div>
					{/if}
				</section>

				<!-- Discussion -->
				<section class="rounded-xl bg-[var(--color-surface)] border border-[var(--color-border)] shadow-[var(--shadow-sm)] overflow-hidden">
					<div class="px-6 py-4 border-b border-[var(--color-border)] flex flex-wrap items-center justify-between gap-3">
						<div class="flex items-center gap-2.5">
							<h2 class="text-sm font-medium text-[var(--color-fg)]">
								Discussion
								<span class="ml-1 font-mono text-xs text-[var(--color-fg-muted)] tabular-nums">
									{comments.length}
								</span>
							</h2>
							{#if threadIsClosed}
								<Badge variant="slate">Closed</Badge>
							{/if}
						</div>

						{#if !hasThread}
							<span class="text-xs text-[var(--color-fg-muted)]">First reply opens thread</span>
						{:else if canWrite}
							<button
								type="button"
								onclick={() => setThreadState(threadIsClosed ? 'open' : 'closed')}
								disabled={isUpdatingThread}
								class="h-8 px-3 rounded-lg border border-[var(--color-border)] bg-[var(--color-surface)] hover:bg-[var(--color-hover)] text-xs font-medium text-[var(--color-fg)] inline-flex items-center gap-1.5 transition-colors duration-150 cursor-pointer disabled:opacity-50"
							>
								{#if threadIsClosed}
									<LockOpen size={14} strokeWidth={1.5} />
									<span>{isUpdatingThread ? 'Reopening…' : 'Reopen'}</span>
								{:else}
									<Lock size={14} strokeWidth={1.5} />
									<span>{isUpdatingThread ? 'Closing…' : 'Close discussion'}</span>
								{/if}
							</button>
						{/if}
					</div>

					{#if threadError}
						<div class="mx-6 mt-4 px-3.5 py-2.5 rounded-lg bg-[var(--color-negative-soft)] text-xs text-[var(--color-negative)]">
							{threadError}
						</div>
					{/if}

					<div class="p-6 space-y-4">
						{#if comments.length === 0}
							<p class="py-4 text-center text-sm text-[var(--color-fg-muted)]">No messages yet</p>
						{:else}
							{#each comments as comment (comment.id)}
								<article
									class="rounded-lg border p-4 space-y-2 {comment.author_role === 'admin'
										? 'border-[color-mix(in_srgb,var(--color-accent)_22%,transparent)] bg-[var(--color-accent-soft)]/50'
										: 'border-[var(--color-border)] bg-[var(--color-canvas)]'}"
								>
									<div class="flex flex-wrap items-center justify-between gap-2 text-xs">
										<span class="font-medium text-[var(--color-fg)]">
											{comment.author_label || (comment.author_role === 'admin' ? 'Team' : 'Reporter')}
										</span>
										<span class="font-mono text-[var(--color-fg-muted)] tabular-nums">
											{formatIssueDate(comment.created_at)}
										</span>
									</div>
									<div class="text-sm text-[var(--color-fg)] leading-relaxed whitespace-pre-wrap break-words">
										{comment.body}
									</div>
								</article>
							{/each}
						{/if}
					</div>

					<!-- Composer -->
					<div class="px-6 pb-6">
						{#if canWrite && threadIsClosed}
							<div class="px-3.5 py-3 rounded-lg bg-[var(--color-raised)] border border-[var(--color-border)] text-xs text-[var(--color-fg-secondary)] inline-flex items-center gap-2 w-full">
								<Lock size={14} strokeWidth={1.5} class="shrink-0" />
								<span>Thread is closed. Reopen to reply.</span>
							</div>
						{:else if canWrite}
							<div class="space-y-3">
								<textarea
									bind:value={commentBody}
									rows="3"
									maxlength={COMMENT_MAX_LEN}
									placeholder="Write a reply"
									class="w-full px-3.5 py-2.5 rounded-lg border border-[var(--color-border)] bg-[var(--color-canvas)] text-sm text-[var(--color-fg)] placeholder:text-[var(--color-fg-muted)] focus:outline-none focus:border-[var(--color-accent)] resize-y"
								></textarea>

								<div class="flex items-center justify-between gap-3">
									<span class="font-mono text-xs text-[var(--color-fg-muted)] tabular-nums">
										{commentBody.length} / {COMMENT_MAX_LEN}
									</span>
									<button
										type="button"
										onclick={postComment}
										disabled={isPosting || !commentBody.trim()}
										class="h-9 px-4 rounded-lg bg-[var(--color-btn-primary)] hover:bg-[var(--color-btn-primary-hover)] text-sm font-medium text-[var(--color-btn-primary-fg)] inline-flex items-center gap-2 transition-colors duration-150 cursor-pointer disabled:opacity-40 disabled:cursor-not-allowed active:scale-[0.98]"
									>
										<Send size={14} strokeWidth={1.5} />
										<span>{isPosting ? 'Sending…' : 'Send reply'}</span>
									</button>
								</div>

								{#if commentError}
									<div class="px-3.5 py-2.5 rounded-lg bg-[var(--color-negative-soft)] text-xs text-[var(--color-negative)]">
										{commentError}
									</div>
								{/if}
							</div>
						{:else}
							<div class="px-3.5 py-3 rounded-lg bg-[var(--color-raised)] border border-[var(--color-border)] text-xs text-[var(--color-fg-secondary)] inline-flex items-center gap-2 w-full">
								<Lock size={14} strokeWidth={1.5} class="shrink-0" />
								<span>Read-only access cannot reply.</span>
							</div>
						{/if}
					</div>
				</section>
			</div>

			<!-- Right column: details + triage + danger -->
			<div class="space-y-6">
				<!-- Details -->
				<section class="rounded-xl bg-[var(--color-surface)] border border-[var(--color-border)] shadow-[var(--shadow-sm)] p-5 space-y-4">
					<h2 class="text-sm font-medium text-[var(--color-fg)]">Details</h2>
					<dl class="space-y-3 text-sm">
						<div class="flex items-center justify-between gap-3">
							<dt class="text-[var(--color-fg-muted)]">Status</dt>
							<dd><Badge variant={statusVariant(issue.status)} dot>{statusLabel(issue.status)}</Badge></dd>
						</div>
						<div class="flex items-center justify-between gap-3">
							<dt class="text-[var(--color-fg-muted)]">Type</dt>
							<dd class="text-[var(--color-fg)]">{typeLabel(issue.type)}</dd>
						</div>
						<div class="flex items-center justify-between gap-3">
							<dt class="text-[var(--color-fg-muted)]">Reporter</dt>
							<dd class="font-mono text-xs text-[var(--color-fg)]">{reporterLabel(issue)}</dd>
						</div>
						<div class="flex items-center justify-between gap-3">
							<dt class="text-[var(--color-fg-muted)]">Filed</dt>
							<dd class="font-mono text-xs text-[var(--color-fg-secondary)] tabular-nums">
								{formatIssueDate(issue.created_at)}
							</dd>
						</div>
						{#if issue.status_by}
							<div class="flex items-center justify-between gap-3">
								<dt class="text-[var(--color-fg-muted)]">Triaged by</dt>
								<dd class="font-mono text-xs text-[var(--color-fg-secondary)] truncate">{issue.status_by}</dd>
							</div>
						{/if}
					</dl>
				</section>

				<!-- Triage -->
				<section class="rounded-xl bg-[var(--color-surface)] border border-[var(--color-border)] shadow-[var(--shadow-sm)] p-5 space-y-4">
					<h2 class="text-sm font-medium text-[var(--color-fg)]">Triage</h2>

					{#if canWrite}
						<div class="space-y-3">
							<div class="space-y-1.5">
								<label for="issue-status" class="block text-xs text-[var(--color-fg-secondary)]">
									Status
								</label>
								<select
									id="issue-status"
									bind:value={selectedStatus}
									class="w-full h-9 px-3 rounded-lg border border-[var(--color-border)] bg-[var(--color-canvas)] text-sm text-[var(--color-fg)] focus:outline-none focus:border-[var(--color-accent)] cursor-pointer"
								>
									{#each ISSUE_STATUSES as status (status.value)}
										<option value={status.value}>{status.label}</option>
									{/each}
								</select>
							</div>

							<div class="space-y-1.5">
								<label for="status-note" class="block text-xs text-[var(--color-fg-secondary)]">
									Note (optional)
								</label>
								<textarea
									id="status-note"
									bind:value={statusNote}
									rows="2"
									maxlength={COMMENT_MAX_LEN}
									disabled={!statusDirty}
									placeholder="Optional note sent with status"
									class="w-full px-3 py-2 rounded-lg border border-[var(--color-border)] bg-[var(--color-canvas)] text-sm text-[var(--color-fg)] placeholder:text-[var(--color-fg-muted)] focus:outline-none focus:border-[var(--color-accent)] resize-y disabled:opacity-50"
								></textarea>
								<p class="text-xs text-[var(--color-fg-muted)]">Notifies reporter in Telegram</p>
							</div>

							<button
								type="button"
								onclick={saveStatus}
								disabled={!statusDirty || isSavingStatus}
								class="w-full h-9 px-4 rounded-lg bg-[var(--color-btn-primary)] hover:bg-[var(--color-btn-primary-hover)] text-sm font-medium text-[var(--color-btn-primary-fg)] transition-colors duration-150 cursor-pointer disabled:opacity-40 disabled:cursor-not-allowed active:scale-[0.98]"
							>
								{isSavingStatus ? 'Saving…' : 'Save status'}
							</button>

							{#if statusError}
								<div class="px-3 py-2 rounded-lg bg-[var(--color-negative-soft)] text-xs text-[var(--color-negative)]">
									{statusError}
								</div>
							{/if}
						</div>
					{:else}
						<p class="text-xs text-[var(--color-fg-muted)]">Read-only access cannot change status.</p>
					{/if}
				</section>

				<!-- Delete -->
				{#if canWrite}
					<section class="rounded-xl bg-[var(--color-surface)] border border-[var(--color-border)] shadow-[var(--shadow-sm)] p-5 flex items-center justify-between gap-4">
						<div class="min-w-0">
							<h2 class="text-sm font-medium text-[var(--color-fg)]">Delete issue</h2>
							<p class="text-xs text-[var(--color-fg-muted)] mt-0.5">Reporter is not notified</p>
						</div>
						<button
							type="button"
							onclick={() => {
								deleteModalOpen = true;
								deleteError = null;
							}}
							class="h-8 px-3 rounded-lg border border-[color-mix(in_srgb,var(--color-negative)_28%,transparent)] bg-[var(--color-negative-soft)] text-xs font-medium text-[var(--color-negative)] inline-flex items-center gap-1.5 hover:opacity-90 transition-opacity cursor-pointer shrink-0"
						>
							<Trash2 size={14} strokeWidth={1.5} />
							<span>Delete</span>
						</button>
					</section>
				{/if}
			</div>
		</div>
	{:else if !isLoading && !error}
		<div class="py-16 text-center text-sm text-[var(--color-fg-muted)]">Issue not found</div>
	{/if}
</div>

<Modal
	open={deleteModalOpen}
	title="Delete issue"
	size="sm"
	onClose={() => {
		deleteModalOpen = false;
	}}
>
	{#if deleteError}
		<div class="mb-4 px-3.5 py-2.5 rounded-lg bg-[var(--color-negative-soft)] text-xs text-[var(--color-negative)]">
			{deleteError}
		</div>
	{/if}

	{#if issue}
		<div class="space-y-2 text-sm text-[var(--color-fg-secondary)]">
			<p>
				Permanently delete <span class="font-mono text-[var(--color-fg)]">#{issue.number}</span>
				<span class="font-medium text-[var(--color-fg)]">{issue.title}</span> and its
				<span class="tabular-nums">{comments.length}</span>
				{comments.length === 1 ? 'message' : 'messages'}?
			</p>
			<p class="text-xs text-[var(--color-fg-muted)]">
				Reporter is not notified. This cannot be undone.
			</p>
		</div>
	{/if}

	{#snippet footer()}
		<!-- svelte-ignore a11y_autofocus -->
		<button
			type="button"
			autofocus
			onclick={() => {
				deleteModalOpen = false;
			}}
			class="h-9 px-4 rounded-lg border border-[var(--color-border)] bg-[var(--color-surface)] hover:bg-[var(--color-hover)] text-sm font-medium text-[var(--color-fg)] transition-colors duration-150 cursor-pointer"
		>
			Cancel
		</button>
		<button
			type="button"
			onclick={deleteIssue}
			disabled={isDeleting}
			class="h-9 px-4 rounded-lg bg-[var(--color-negative)] hover:opacity-90 text-sm font-medium text-white transition-opacity cursor-pointer disabled:opacity-50"
		>
			{isDeleting ? 'Deleting…' : 'Delete permanently'}
		</button>
	{/snippet}
</Modal>
