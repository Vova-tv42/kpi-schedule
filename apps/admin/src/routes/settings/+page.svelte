<script lang="ts">
	import { onMount } from 'svelte';
	import { page } from '$app/state';
	import Modal from '$lib/components/Modal.svelte';
	import Badge from '$lib/components/Badge.svelte';
	import { RefreshCw, UserPlus, Trash2, Check } from 'lucide-svelte';

	interface AdminUser {
		id: string;
		email: string;
		role: 'read-only' | 'read-write';
		created_at: string;
		created_by: string;
	}

	const user = $derived(page.data.user);
	const isReadOnly = $derived(user?.role === 'read-only');
	const isSuperadmin = $derived(!!user?.isSuperadmin);

	const RETENTION_PRESETS = [
		{ label: '24h', hours: 24 },
		{ label: '72h', hours: 72 },
		{ label: '7d', hours: 168 },
		{ label: '14d', hours: 336 },
		{ label: '30d', hours: 720 }
	];

	// Retention & cleanup state
	let retentionHours = $state<number>(72);
	let isSaving = $state<boolean>(false);
	let isCleaning = $state<boolean>(false);
	let saveMessage = $state<string | null>(null);
	let cleanupMessage = $state<string | null>(null);
	let settingsError = $state<string | null>(null);

	// Admin access state (superadmin only)
	let superadminEmail = $state<string>('');
	let admins = $state<AdminUser[]>([]);
	let adminsLoading = $state<boolean>(false);
	let adminsError = $state<string | null>(null);

	// Add admin modal
	let addModalOpen = $state<boolean>(false);
	let newEmail = $state<string>('');
	let newRole = $state<'read-only' | 'read-write'>('read-only');
	let isAdding = $state<boolean>(false);
	let addError = $state<string | null>(null);

	// Revoke admin modal
	let revokeTarget = $state<AdminUser | null>(null);
	let isRevoking = $state<boolean>(false);

	async function loadSettings() {
		settingsError = null;
		try {
			const res = await fetch('/api/settings');
			if (res.ok) {
				const data = await res.json();
				retentionHours = data.retention_hours || 72;
			}
		} catch (err: unknown) {
			settingsError = err instanceof Error ? err.message : 'Failed to load settings';
		}
	}

	async function handleSaveSettings() {
		if (isReadOnly) return;
		isSaving = true;
		saveMessage = null;
		settingsError = null;

		try {
			const res = await fetch('/api/settings', {
				method: 'POST',
				headers: { 'Content-Type': 'application/json' },
				body: JSON.stringify({ retention_hours: retentionHours })
			});

			if (res.ok) {
				saveMessage = `Saved (${retentionHours}h)`;
			} else {
				const data = await res.json().catch(() => null);
				settingsError = data?.error || 'Failed to save retention';
			}
		} catch (err: unknown) {
			settingsError = err instanceof Error ? err.message : 'Network error';
		} finally {
			isSaving = false;
		}
	}

	async function handleTriggerCleanup() {
		if (isReadOnly) return;
		isCleaning = true;
		cleanupMessage = null;
		settingsError = null;

		try {
			const res = await fetch('/api/cron/cleanup', { method: 'POST' });
			const data = await res.json().catch(() => null);
			if (res.ok) {
				cleanupMessage = `Deleted ${data?.deleted_count ?? 0} expired records`;
			} else {
				settingsError = data?.error || 'Failed to run cleanup';
			}
		} catch (err: unknown) {
			settingsError = err instanceof Error ? err.message : 'Network error';
		} finally {
			isCleaning = false;
		}
	}

	async function loadAdmins() {
		if (!isSuperadmin) return;
		adminsLoading = true;
		adminsError = null;
		try {
			const res = await fetch('/api/admins');
			if (res.ok) {
				const data = await res.json();
				superadminEmail = data.superadmin || '';
				admins = data.admins || [];
			} else {
				const err = await res.json().catch(() => null);
				adminsError = err?.error || `HTTP ${res.status}`;
			}
		} catch (err: unknown) {
			adminsError = err instanceof Error ? err.message : 'Failed to load admins';
		} finally {
			adminsLoading = false;
		}
	}

	async function handleAddAdmin() {
		const trimmed = newEmail.trim().toLowerCase();
		if (!trimmed || !trimmed.includes('@')) {
			addError = 'Enter a valid email address';
			return;
		}

		isAdding = true;
		addError = null;
		try {
			const res = await fetch('/api/admins', {
				method: 'POST',
				headers: { 'Content-Type': 'application/json' },
				body: JSON.stringify({ email: trimmed, role: newRole })
			});

			const data = await res.json().catch(() => null);
			if (res.ok) {
				newEmail = '';
				newRole = 'read-only';
				addModalOpen = false;
				await loadAdmins();
			} else {
				addError = data?.error || 'Failed to add admin';
			}
		} catch (err: unknown) {
			addError = err instanceof Error ? err.message : 'Network error';
		} finally {
			isAdding = false;
		}
	}

	async function handleRoleChange(id: string, role: 'read-only' | 'read-write') {
		try {
			const res = await fetch('/api/admins', {
				method: 'PATCH',
				headers: { 'Content-Type': 'application/json' },
				body: JSON.stringify({ id, role })
			});
			if (res.ok) {
				await loadAdmins();
			}
		} catch {
			// Keep previous role display
		}
	}

	async function confirmRevokeAdmin() {
		if (!revokeTarget) return;
		isRevoking = true;
		try {
			const res = await fetch(`/api/admins?id=${encodeURIComponent(revokeTarget.id)}`, {
				method: 'DELETE'
			});
			if (res.ok) {
				revokeTarget = null;
				await loadAdmins();
			}
		} finally {
			isRevoking = false;
		}
	}

	function formatDate(iso: string) {
		try {
			return new Date(iso).toLocaleDateString([], {
				year: 'numeric',
				month: 'short',
				day: 'numeric'
			});
		} catch {
			return iso;
		}
	}

	onMount(() => {
		loadSettings();
		if (isSuperadmin) {
			loadAdmins();
		}
	});
</script>

<svelte:head>
	<title>Settings · KPI Schedule Admin</title>
</svelte:head>

<div class="max-w-4xl space-y-8 page-enter">
	<h1 class="text-2xl font-medium text-[var(--color-fg)] tracking-[-0.015em]">Settings</h1>

	<!-- Section 1: Telemetry retention & cleanup -->
	<section class="rounded-xl bg-[var(--color-surface)] border border-[var(--color-border)] shadow-[var(--shadow-sm)] overflow-hidden">
		<div class="p-6 space-y-4">
			<div class="space-y-1">
				<h2 class="text-base font-medium text-[var(--color-fg)]">Telemetry retention</h2>
				<p class="text-sm text-[var(--color-fg-secondary)]">
					Events older than this window are pruned automatically.
				</p>
			</div>

			{#if settingsError}
				<div class="px-3.5 py-2.5 rounded-lg bg-[var(--color-negative-soft)] text-xs text-[var(--color-negative)]">
					{settingsError}
				</div>
			{/if}

			<div class="flex flex-wrap items-center gap-1.5">
				{#each RETENTION_PRESETS as preset (preset.hours)}
					<button
						type="button"
						disabled={isReadOnly}
						onclick={() => {
							retentionHours = preset.hours;
							saveMessage = null;
						}}
						class="h-8 px-3 rounded-lg border text-xs font-mono font-medium transition-colors duration-150 cursor-pointer disabled:opacity-50 disabled:cursor-not-allowed {retentionHours === preset.hours
							? 'border-[var(--color-accent)] bg-[var(--color-accent-soft)] text-[var(--color-accent)]'
							: 'border-[var(--color-border)] bg-[var(--color-surface)] text-[var(--color-fg-secondary)] hover:bg-[var(--color-hover)] hover:text-[var(--color-fg)]'}"
					>
						{preset.label}
					</button>
				{/each}
			</div>

			<div class="flex flex-wrap items-end gap-3 pt-1">
				<div class="space-y-1.5">
					<label for="retention-hours" class="block text-xs text-[var(--color-fg-secondary)]">
						Hours
					</label>
					<input
						id="retention-hours"
						type="number"
						min="1"
						max="720"
						bind:value={retentionHours}
						disabled={isReadOnly}
						class="w-32 h-9 px-3 rounded-lg border border-[var(--color-border)] bg-[var(--color-canvas)] font-mono text-sm text-[var(--color-fg)] tabular-nums focus:outline-none focus:border-[var(--color-accent)] disabled:opacity-50"
					/>
				</div>

				{#if !isReadOnly}
					<button
						type="button"
						onclick={handleSaveSettings}
						disabled={isSaving}
						class="h-9 px-4 rounded-lg bg-[var(--color-btn-primary)] hover:bg-[var(--color-btn-primary-hover)] text-sm font-medium text-[var(--color-btn-primary-fg)] transition-colors duration-150 cursor-pointer disabled:opacity-50 active:scale-[0.98]"
					>
						{isSaving ? 'Saving…' : 'Save'}
					</button>
				{/if}

				{#if saveMessage}
					<span class="text-xs text-[var(--color-positive)] inline-flex items-center gap-1 h-9">
						<Check size={14} strokeWidth={1.5} />
						<span>{saveMessage}</span>
					</span>
				{/if}
			</div>

			<p class="text-xs text-[var(--color-fg-muted)]">Default 72h · Max 720h (30 days)</p>
		</div>

		<div class="px-6 py-4 border-t border-[var(--color-border)] bg-[var(--color-canvas)]/40 flex flex-wrap items-center justify-between gap-4">
			<div>
				<div class="text-sm font-medium text-[var(--color-fg)]">Prune expired events</div>
				<div class="text-xs text-[var(--color-fg-muted)] mt-0.5 tabular-nums">
					{#if cleanupMessage}
						<span class="text-[var(--color-positive)]">{cleanupMessage}</span>
					{:else}
						Removes records older than {retentionHours}h
					{/if}
				</div>
			</div>

			<button
				type="button"
				onclick={handleTriggerCleanup}
				disabled={isCleaning || isReadOnly}
				class="h-9 px-3.5 rounded-lg border border-[var(--color-border)] bg-[var(--color-surface)] hover:bg-[var(--color-hover)] text-sm font-medium text-[var(--color-fg)] transition-colors duration-150 cursor-pointer disabled:opacity-40 disabled:cursor-not-allowed shrink-0"
			>
				{isCleaning ? 'Running…' : 'Run cleanup'}
			</button>
		</div>
	</section>

	<!-- Section 2: Admin access (superadmin only, consolidated from /admins) -->
	{#if isSuperadmin}
		<section
			id="access"
			class="rounded-xl bg-[var(--color-surface)] border border-[var(--color-border)] shadow-[var(--shadow-sm)] overflow-hidden scroll-mt-20"
		>
			<div class="px-6 py-5 border-b border-[var(--color-border)] flex flex-wrap items-center justify-between gap-4">
				<div class="space-y-0.5">
					<h2 class="text-base font-medium text-[var(--color-fg)]">Admin access</h2>
					<p class="text-sm text-[var(--color-fg-secondary)]">Google accounts allowed to sign in</p>
				</div>

				<div class="flex items-center gap-2">
					<button
						type="button"
						onclick={loadAdmins}
						disabled={adminsLoading}
						aria-label="Refresh admins"
						class="h-9 w-9 inline-flex items-center justify-center rounded-lg border border-[var(--color-border)] bg-[var(--color-surface)] hover:bg-[var(--color-hover)] text-[var(--color-fg)] transition-colors duration-150 cursor-pointer disabled:opacity-50"
					>
						<RefreshCw size={15} strokeWidth={1.5} class={adminsLoading ? 'animate-spin' : ''} />
					</button>

					<button
						type="button"
						onclick={() => {
							addModalOpen = true;
							addError = null;
						}}
						class="h-9 px-3.5 rounded-lg bg-[var(--color-btn-primary)] hover:bg-[var(--color-btn-primary-hover)] text-sm font-medium text-[var(--color-btn-primary-fg)] inline-flex items-center gap-2 transition-colors duration-150 cursor-pointer active:scale-[0.98]"
					>
						<UserPlus size={15} strokeWidth={1.5} />
						<span>Add admin</span>
					</button>
				</div>
			</div>

			{#if adminsError}
				<div class="mx-6 mt-4 px-3.5 py-2.5 rounded-lg bg-[var(--color-negative-soft)] text-xs text-[var(--color-negative)]">
					{adminsError}
				</div>
			{/if}

			<!-- Primary superadmin row -->
			<div class="px-6 py-4 border-b border-[var(--color-border)] flex flex-wrap items-center justify-between gap-3 bg-[var(--color-canvas)]/40">
				<div class="flex items-center gap-2.5 min-w-0">
					<span class="font-mono text-sm text-[var(--color-fg)] truncate">
						{superadminEmail || '—'}
					</span>
					<Badge variant="lime">Superadmin</Badge>
				</div>
				<span class="text-xs text-[var(--color-fg-muted)]">Configured via env</span>
			</div>

			<!-- Secondary admins table -->
			<!-- svelte-ignore a11y_no_noninteractive_tabindex -->
			<div class="table-region" tabindex="0" role="region" aria-label="Authorized admins">
				<table class="w-full text-left border-collapse">
					<thead>
						<tr class="border-b border-[var(--color-border)] text-xs text-[var(--color-fg-muted)]">
							<th class="py-2.5 px-6 font-medium">Email</th>
							<th class="py-2.5 px-4 font-medium whitespace-nowrap">Role</th>
							<th class="py-2.5 px-4 font-medium whitespace-nowrap">Added</th>
							<th class="py-2.5 px-4 font-medium whitespace-nowrap hidden sm:table-cell">Added by</th>
							<th class="py-2.5 px-6 font-medium text-right w-16"></th>
						</tr>
					</thead>
					<tbody class="divide-y divide-[var(--color-border)] text-sm">
						{#if adminsLoading && admins.length === 0}
							<tr>
								<td colspan="5" class="py-10 text-center text-sm text-[var(--color-fg-muted)]">
									Loading admins…
								</td>
							</tr>
						{:else if admins.length === 0}
							<tr>
								<td colspan="5" class="py-10 text-center text-sm text-[var(--color-fg-muted)]">
									No additional admins added
								</td>
							</tr>
						{:else}
							{#each admins as admin (admin.id)}
								<tr class="hover:bg-[var(--color-hover)]/60 transition-colors duration-150">
									<td class="py-3 px-6 font-mono text-xs text-[var(--color-fg)]">
										{admin.email}
									</td>
									<td class="py-3 px-4 whitespace-nowrap">
										<select
											value={admin.role}
											aria-label="Role for {admin.email}"
											onchange={(e) =>
												handleRoleChange(
													admin.id,
													e.currentTarget.value as 'read-only' | 'read-write'
												)}
											class="h-8 px-2.5 rounded-lg border border-[var(--color-border)] bg-[var(--color-surface)] text-xs text-[var(--color-fg)] focus:outline-none focus:border-[var(--color-accent)] cursor-pointer"
										>
											<option value="read-only">Read only</option>
											<option value="read-write">Read & write</option>
										</select>
									</td>
									<td class="py-3 px-4 font-mono text-xs text-[var(--color-fg-secondary)] tabular-nums whitespace-nowrap">
										{formatDate(admin.created_at)}
									</td>
									<td class="py-3 px-4 font-mono text-xs text-[var(--color-fg-muted)] whitespace-nowrap hidden sm:table-cell">
										{admin.created_by || 'superadmin'}
									</td>
									<td class="py-3 px-6 text-right whitespace-nowrap">
										<button
											type="button"
											onclick={() => (revokeTarget = admin)}
											aria-label="Revoke access for {admin.email}"
											class="h-8 w-8 inline-flex items-center justify-center rounded-lg text-[var(--color-fg-muted)] hover:text-[var(--color-negative)] hover:bg-[var(--color-negative-soft)] transition-colors duration-150 cursor-pointer"
										>
											<Trash2 size={15} strokeWidth={1.5} />
										</button>
									</td>
								</tr>
							{/each}
						{/if}
					</tbody>
				</table>
			</div>
		</section>
	{/if}
</div>

<!-- Add Admin Modal -->
<Modal
	open={addModalOpen}
	title="Add admin"
	size="sm"
	onClose={() => {
		addModalOpen = false;
	}}
>
	{#if addError}
		<div class="mb-4 px-3.5 py-2.5 rounded-lg bg-[var(--color-negative-soft)] text-xs text-[var(--color-negative)]">
			{addError}
		</div>
	{/if}

	<div class="space-y-4">
		<div class="space-y-1.5">
			<label for="admin-email" class="block text-xs text-[var(--color-fg-secondary)]">
				Google email
			</label>
			<input
				id="admin-email"
				type="email"
				bind:value={newEmail}
				placeholder="name@example.com"
				class="w-full h-9 px-3 rounded-lg border border-[var(--color-border)] bg-[var(--color-canvas)] text-sm text-[var(--color-fg)] placeholder:text-[var(--color-fg-muted)] focus:outline-none focus:border-[var(--color-accent)]"
			/>
		</div>

		<fieldset class="space-y-2">
			<legend class="text-xs text-[var(--color-fg-secondary)]">Role</legend>
			<div class="grid grid-cols-2 gap-2.5">
				<label
					class="p-3 rounded-lg border cursor-pointer transition-colors duration-150 {newRole === 'read-only'
						? 'border-[var(--color-accent)] bg-[var(--color-accent-soft)]'
						: 'border-[var(--color-border)] bg-[var(--color-canvas)] hover:bg-[var(--color-hover)]'}"
				>
					<div class="flex items-center gap-2">
						<input type="radio" bind:group={newRole} value="read-only" />
						<span class="text-sm font-medium text-[var(--color-fg)]">Read only</span>
					</div>
					<p class="text-xs text-[var(--color-fg-muted)] mt-1">View data only</p>
				</label>

				<label
					class="p-3 rounded-lg border cursor-pointer transition-colors duration-150 {newRole === 'read-write'
						? 'border-[var(--color-accent)] bg-[var(--color-accent-soft)]'
						: 'border-[var(--color-border)] bg-[var(--color-canvas)] hover:bg-[var(--color-hover)]'}"
				>
					<div class="flex items-center gap-2">
						<input type="radio" bind:group={newRole} value="read-write" />
						<span class="text-sm font-medium text-[var(--color-fg)]">Read & write</span>
					</div>
					<p class="text-xs text-[var(--color-fg-muted)] mt-1">Edit rows, SQL & issues</p>
				</label>
			</div>
		</fieldset>
	</div>

	{#snippet footer()}
		<button
			type="button"
			onclick={() => {
				addModalOpen = false;
			}}
			class="h-9 px-4 rounded-lg border border-[var(--color-border)] bg-[var(--color-surface)] hover:bg-[var(--color-hover)] text-sm font-medium text-[var(--color-fg)] transition-colors duration-150 cursor-pointer"
		>
			Cancel
		</button>
		<button
			type="button"
			onclick={handleAddAdmin}
			disabled={isAdding || !newEmail.trim()}
			class="h-9 px-4 rounded-lg bg-[var(--color-btn-primary)] hover:bg-[var(--color-btn-primary-hover)] text-sm font-medium text-[var(--color-btn-primary-fg)] transition-colors duration-150 cursor-pointer disabled:opacity-40 active:scale-[0.98]"
		>
			{isAdding ? 'Adding…' : 'Authorize'}
		</button>
	{/snippet}
</Modal>

<!-- Revoke Admin Confirmation Modal -->
<Modal
	open={revokeTarget !== null}
	title="Revoke access"
	size="sm"
	onClose={() => {
		revokeTarget = null;
	}}
>
	{#if revokeTarget}
		<p class="text-sm text-[var(--color-fg-secondary)] leading-relaxed">
			Remove <span class="font-mono text-[var(--color-fg)]">{revokeTarget.email}</span>? Their active sessions will be invalidated immediately.
		</p>
	{/if}

	{#snippet footer()}
		<!-- svelte-ignore a11y_autofocus -->
		<button
			type="button"
			autofocus
			onclick={() => {
				revokeTarget = null;
			}}
			class="h-9 px-4 rounded-lg border border-[var(--color-border)] bg-[var(--color-surface)] hover:bg-[var(--color-hover)] text-sm font-medium text-[var(--color-fg)] transition-colors duration-150 cursor-pointer"
		>
			Cancel
		</button>
		<button
			type="button"
			onclick={confirmRevokeAdmin}
			disabled={isRevoking}
			class="h-9 px-4 rounded-lg bg-[var(--color-negative)] hover:opacity-90 text-sm font-medium text-white transition-opacity cursor-pointer disabled:opacity-50"
		>
			{isRevoking ? 'Revoking…' : 'Revoke access'}
		</button>
	{/snippet}
</Modal>
