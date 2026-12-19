<script lang="ts">
	import { page } from '$app/state';
	import BrandMark from './BrandMark.svelte';
	import {
		LayoutDashboard,
		Activity,
		Inbox,
		Database,
		Settings,
		LogOut,
		X
	} from 'lucide-svelte';

	interface Props {
		user: {
			email: string;
			role: string;
			isSuperadmin: boolean;
		} | null;
		mobileOpen?: boolean;
		onCloseMobile?: () => void;
	}

	let { user, mobileOpen = false, onCloseMobile }: Props = $props();

	const pathname = $derived(page.url.pathname);

	const isOverviewActive = $derived(pathname === '/');
	const isActionsActive = $derived(pathname.startsWith('/actions'));
	const isIssuesActive = $derived(pathname.startsWith('/issues'));
	const isDatabaseActive = $derived(pathname.startsWith('/database'));
	const isSettingsActive = $derived(
		pathname.startsWith('/settings') || pathname.startsWith('/admins')
	);

	const roleLabel = $derived(
		user?.isSuperadmin
			? 'Superadmin'
			: user?.role === 'read-write'
				? 'Read & write'
				: 'Read only'
	);

	function handleLinkClick() {
		onCloseMobile?.();
	}
</script>

{#if mobileOpen}
	<div
		role="button"
		tabindex="0"
		aria-label="Close navigation menu"
		class="fixed inset-0 bg-black/50 z-40 lg:hidden backdrop-blur-[2px]"
		onclick={onCloseMobile}
		onkeydown={(e) => {
			if (e.key === 'Enter' || e.key === ' ') onCloseMobile?.();
		}}
	></div>
{/if}

<aside
	class="w-64 bg-[var(--color-sidebar)] border-r border-[var(--color-border)] flex flex-col shrink-0 select-none fixed inset-y-0 left-0 z-50 transition-[transform] duration-200 ease-[var(--ease-out)] lg:static lg:translate-x-0 {mobileOpen
		? 'translate-x-0 shadow-[var(--shadow-float)]'
		: '-translate-x-full'}"
>
	<!-- Brand header -->
	<div class="h-14 px-4 border-b border-[var(--color-border)] flex items-center justify-between shrink-0">
		<a href="/" onclick={handleLinkClick} class="flex items-center gap-2.5 min-w-0">
			<BrandMark size={20} class="shrink-0 text-[var(--color-fg)]" />
			<span class="text-sm font-medium text-[var(--color-fg)] truncate">KPI Schedule</span>
			<span class="text-xs font-mono text-[var(--color-fg-muted)]">Admin</span>
		</a>

		<button
			type="button"
			onclick={onCloseMobile}
			class="lg:hidden h-8 w-8 inline-flex items-center justify-center rounded-lg text-[var(--color-fg-muted)] hover:text-[var(--color-fg)] hover:bg-[var(--color-hover)] transition-colors duration-150 cursor-pointer"
			aria-label="Close menu"
		>
			<X size={16} strokeWidth={1.5} />
		</button>
	</div>

	<!-- Primary navigation -->
	<nav aria-label="Main navigation" class="flex-1 px-3 py-4 overflow-y-auto">
		<div class="px-3 pt-1 pb-2 text-xs text-[var(--color-fg-muted)]">Observe</div>
		<div class="space-y-1">
			<a
				href="/"
				onclick={handleLinkClick}
				aria-current={isOverviewActive ? 'page' : undefined}
				class="h-9 px-3 rounded-lg flex items-center gap-2.5 text-sm border transition-colors duration-150 {isOverviewActive
					? 'bg-[var(--color-raised)] text-[var(--color-fg)] font-medium border-[var(--color-border)] dark:shadow-[inset_0_1px_0_rgba(255,255,255,0.06)]'
					: 'border-transparent text-[var(--color-fg-secondary)] hover:bg-[var(--color-hover)] hover:text-[var(--color-fg)]'}"
			>
				<span class="w-4 inline-flex items-center justify-center shrink-0">
					<LayoutDashboard size={16} strokeWidth={1.5} />
				</span>
				<span>Overview</span>
			</a>

			<a
				href="/actions"
				onclick={handleLinkClick}
				aria-current={isActionsActive ? 'page' : undefined}
				class="h-9 px-3 rounded-lg flex items-center gap-2.5 text-sm border transition-colors duration-150 {isActionsActive
					? 'bg-[var(--color-raised)] text-[var(--color-fg)] font-medium border-[var(--color-border)] dark:shadow-[inset_0_1px_0_rgba(255,255,255,0.06)]'
					: 'border-transparent text-[var(--color-fg-secondary)] hover:bg-[var(--color-hover)] hover:text-[var(--color-fg)]'}"
			>
				<span class="w-4 inline-flex items-center justify-center shrink-0">
					<Activity size={16} strokeWidth={1.5} />
				</span>
				<span>Activity</span>
			</a>

			<a
				href="/issues"
				onclick={handleLinkClick}
				aria-current={isIssuesActive ? 'page' : undefined}
				class="h-9 px-3 rounded-lg flex items-center justify-between gap-2 text-sm border transition-colors duration-150 {isIssuesActive
					? 'bg-[var(--color-raised)] text-[var(--color-fg)] font-medium border-[var(--color-border)] dark:shadow-[inset_0_1px_0_rgba(255,255,255,0.06)]'
					: 'border-transparent text-[var(--color-fg-secondary)] hover:bg-[var(--color-hover)] hover:text-[var(--color-fg)]'}"
			>
				<span class="flex items-center gap-2.5 min-w-0">
					<span class="w-4 inline-flex items-center justify-center shrink-0">
						<Inbox size={16} strokeWidth={1.5} />
					</span>
					<span>Issues</span>
				</span>
				{#if user?.role === 'read-only'}
					<span class="text-xs font-mono text-[var(--color-fg-muted)]">RO</span>
				{/if}
			</a>
		</div>

		<div class="px-3 pt-6 pb-2 text-xs text-[var(--color-fg-muted)]">System</div>
		<div class="space-y-1">
			<a
				href="/database"
				onclick={handleLinkClick}
				aria-current={isDatabaseActive ? 'page' : undefined}
				class="h-9 px-3 rounded-lg flex items-center gap-2.5 text-sm border transition-colors duration-150 {isDatabaseActive
					? 'bg-[var(--color-raised)] text-[var(--color-fg)] font-medium border-[var(--color-border)] dark:shadow-[inset_0_1px_0_rgba(255,255,255,0.06)]'
					: 'border-transparent text-[var(--color-fg-secondary)] hover:bg-[var(--color-hover)] hover:text-[var(--color-fg)]'}"
			>
				<span class="w-4 inline-flex items-center justify-center shrink-0">
					<Database size={16} strokeWidth={1.5} />
				</span>
				<span>Database</span>
			</a>

			<a
				href="/settings"
				onclick={handleLinkClick}
				aria-current={isSettingsActive ? 'page' : undefined}
				class="h-9 px-3 rounded-lg flex items-center gap-2.5 text-sm border transition-colors duration-150 {isSettingsActive
					? 'bg-[var(--color-raised)] text-[var(--color-fg)] font-medium border-[var(--color-border)] dark:shadow-[inset_0_1px_0_rgba(255,255,255,0.06)]'
					: 'border-transparent text-[var(--color-fg-secondary)] hover:bg-[var(--color-hover)] hover:text-[var(--color-fg)]'}"
			>
				<span class="w-4 inline-flex items-center justify-center shrink-0">
					<Settings size={16} strokeWidth={1.5} />
				</span>
				<span>Settings</span>
			</a>
		</div>
	</nav>

	<!-- Account footer -->
	{#if user}
		<div class="p-3 border-t border-[var(--color-border)] space-y-2 shrink-0">
			<div class="px-2 py-1 min-w-0">
				<div class="text-xs font-medium text-[var(--color-fg)] truncate" title={user.email}>
					{user.email}
				</div>
				<div class="text-xs text-[var(--color-fg-muted)] mt-0.5">{roleLabel}</div>
			</div>
			<a
				href="/auth/logout"
				class="h-8 px-2 rounded-lg flex items-center gap-2 text-xs text-[var(--color-fg-secondary)] hover:text-[var(--color-negative)] hover:bg-[var(--color-negative-soft)] transition-colors duration-150"
			>
				<LogOut size={14} strokeWidth={1.5} />
				<span>Sign out</span>
			</a>
		</div>
	{/if}
</aside>
