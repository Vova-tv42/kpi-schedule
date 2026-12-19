<script lang="ts">
	import { onMount, onDestroy } from 'svelte';
	import { page } from '$app/state';
	import { serverStatus } from '$lib/server-status-store.svelte';
	import ThemeToggle from './ThemeToggle.svelte';
	import { RefreshCw, Menu } from 'lucide-svelte';

	interface Props {
		user?: {
			email: string;
			role: string;
			isSuperadmin: boolean;
		} | null;
		onToggleMobile?: () => void;
	}

	let { onToggleMobile }: Props = $props();

	onMount(() => {
		serverStatus.startPolling(20000);
	});

	onDestroy(() => {
		serverStatus.stopPolling();
	});

	const vmStatus = $derived(serverStatus.data.status);
	const region = $derived(serverStatus.data.region);
	const pathname = $derived(page.url.pathname);

	const sectionLabel = $derived.by(() => {
		if (pathname === '/') return 'Overview';
		if (pathname.startsWith('/actions')) return 'Activity';
		if (pathname.startsWith('/issues')) return 'Issues';
		if (pathname.startsWith('/database/query')) return 'Database / SQL console';
		if (pathname.startsWith('/database/')) return `Database / ${decodeURIComponent(pathname.split('/')[2] ?? '')}`;
		if (pathname.startsWith('/database')) return 'Database';
		if (pathname.startsWith('/settings') || pathname.startsWith('/admins')) return 'Settings';
		return 'Admin';
	});

	const statusMeta = $derived.by(() => {
		switch (vmStatus) {
			case 'awake':
				return { label: 'Awake', dot: 'var(--color-positive)' };
			case 'sleeping':
				return { label: 'Standby', dot: 'var(--color-warning)' };
			case 'transitioning':
				return { label: 'Starting', dot: 'var(--color-warning)' };
			case 'loading':
				return { label: 'Checking', dot: 'var(--color-fg-muted)' };
			case 'unconfigured':
				return { label: 'Unconfigured', dot: 'var(--color-fg-muted)' };
			default:
				return { label: 'Offline', dot: 'var(--color-negative)' };
		}
	});
</script>

<header
	class="h-14 border-b border-[var(--color-border)] bg-[var(--color-canvas)]/90 backdrop-blur-sm px-4 sm:px-8 flex items-center justify-between gap-4 shrink-0 select-none sticky top-0 z-30"
>
	<div class="flex items-center gap-3 min-w-0">
		<button
			type="button"
			onclick={onToggleMobile}
			class="lg:hidden h-8 w-8 inline-flex items-center justify-center rounded-lg border border-[var(--color-border)] bg-[var(--color-surface)] text-[var(--color-fg-secondary)] hover:bg-[var(--color-hover)] hover:text-[var(--color-fg)] transition-colors duration-150 cursor-pointer shrink-0"
			aria-label="Open menu"
		>
			<Menu size={16} strokeWidth={1.5} />
		</button>

		<span class="text-sm text-[var(--color-fg-secondary)] truncate">{sectionLabel}</span>
	</div>

	<div class="flex items-center gap-2 shrink-0">
		<!-- Signature: Fly.io Scale-to-Zero live status indicator -->
		<div
			class="h-8 pl-3 pr-1 rounded-lg border border-[var(--color-border)] bg-[var(--color-surface)] flex items-center gap-2 text-xs"
			title="Fly.io main server state (polled without waking)"
		>
			<span
				class="w-1.5 h-1.5 rounded-full shrink-0"
				style="background-color: {statusMeta.dot}"
			></span>
			<span class="font-medium text-[var(--color-fg)]">{statusMeta.label}</span>
			{#if region}
				<span class="hidden sm:inline font-mono text-[var(--color-fg-muted)] border-l border-[var(--color-border)] pl-2">
					{region.toLowerCase()}
				</span>
			{/if}
			<button
				type="button"
				onclick={() => serverStatus.checkStatus()}
				disabled={serverStatus.isChecking}
				class="h-6 w-6 inline-flex items-center justify-center rounded-md text-[var(--color-fg-muted)] hover:text-[var(--color-fg)] hover:bg-[var(--color-hover)] transition-colors duration-150 cursor-pointer disabled:opacity-50"
				title="Check server status (does not wake)"
				aria-label="Check server status"
			>
				<RefreshCw size={13} strokeWidth={1.5} class={serverStatus.isChecking ? 'animate-spin' : ''} />
			</button>
		</div>

		<ThemeToggle />
	</div>
</header>
