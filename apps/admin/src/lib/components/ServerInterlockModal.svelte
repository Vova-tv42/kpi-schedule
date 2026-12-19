<script lang="ts">
	import Modal from './Modal.svelte';

	let {
		open = false,
		actionTitle = 'Main server request',
		onProceed,
		onCancel
	}: {
		open: boolean;
		actionTitle?: string;
		onProceed: () => void;
		onCancel: () => void;
	} = $props();
</script>

<Modal {open} title="Wake server" size="sm" onClose={onCancel}>
	<div class="space-y-4">
		<div class="px-3 py-2 rounded-lg bg-[var(--color-raised)] border border-[var(--color-border)] font-mono text-xs text-[var(--color-fg)] truncate">
			{actionTitle}
		</div>
		<p class="text-sm text-[var(--color-fg-secondary)] leading-relaxed">
			The Fly.io server is in standby. Continuing starts a cold boot (~500 ms) and keeps it awake for 15 minutes.
		</p>
	</div>

	{#snippet footer()}
		<!-- svelte-ignore a11y_autofocus -->
		<button
			type="button"
			autofocus
			onclick={onCancel}
			class="h-9 px-4 rounded-lg border border-[var(--color-border)] bg-[var(--color-surface)] hover:bg-[var(--color-hover)] text-sm font-medium text-[var(--color-fg)] transition-colors duration-150 cursor-pointer"
		>
			Keep sleeping
		</button>
		<button
			type="button"
			onclick={onProceed}
			class="h-9 px-4 rounded-lg bg-[var(--color-btn-primary)] hover:bg-[var(--color-btn-primary-hover)] text-sm font-medium text-[var(--color-btn-primary-fg)] transition-colors duration-150 cursor-pointer active:scale-[0.98]"
		>
			Wake server
		</button>
	{/snippet}
</Modal>
