<script lang="ts">
	import type { Snippet } from 'svelte';
	import { X } from 'lucide-svelte';

	interface Props {
		open: boolean;
		title: string;
		description?: string;
		size?: 'sm' | 'md' | 'lg';
		onClose: () => void;
		children?: Snippet;
		footer?: Snippet;
	}

	let {
		open,
		title,
		description,
		size = 'md',
		onClose,
		children,
		footer
	}: Props = $props();

	let dialogEl = $state<HTMLDialogElement | null>(null);
	const titleId = $props.id();

	const widthClass = $derived(
		size === 'sm' ? 'max-w-md' : size === 'lg' ? 'max-w-2xl' : 'max-w-xl'
	);

	$effect(() => {
		const el = dialogEl;
		if (!el) return;

		if (open) {
			if (!el.open) {
				el.showModal();
			}
		} else if (el.open) {
			el.close();
		}
	});

	// Fallback light-dismiss for browsers without native <dialog closedby="any">
	$effect(() => {
		const el = dialogEl;
		if (!el || typeof HTMLDialogElement === 'undefined') return;
		if ('closedBy' in HTMLDialogElement.prototype) return;

		const isOutside = (e: PointerEvent) => {
			const r = el.getBoundingClientRect();
			return e.clientX < r.left || e.clientX > r.right || e.clientY < r.top || e.clientY > r.bottom;
		};

		let pressedOutside = false;

		const onPointerDown = (e: PointerEvent) => {
			pressedOutside = isOutside(e);
		};

		const onPointerUp = (e: PointerEvent) => {
			if (pressedOutside && isOutside(e) && el.open) {
				el.close();
			}
			pressedOutside = false;
		};

		el.addEventListener('pointerdown', onPointerDown);
		el.addEventListener('pointerup', onPointerUp);
		return () => {
			el.removeEventListener('pointerdown', onPointerDown);
			el.removeEventListener('pointerup', onPointerUp);
		};
	});

	function handleNativeClose() {
		if (dialogEl) {
			dialogEl.returnValue = '';
		}
		if (open) {
			onClose();
		}
	}
</script>

<dialog
	bind:this={dialogEl}
	{...({ closedby: 'any' } as Record<string, string>)}
	aria-labelledby={titleId}
	onclose={handleNativeClose}
	class="admin-dialog m-auto w-[calc(100%-2rem)] {widthClass} max-h-[calc(100dvh-2rem)] p-0 rounded-2xl bg-[var(--color-surface)] text-[var(--color-fg)] border border-[var(--color-border-strong)] shadow-[var(--shadow-float)] overflow-hidden"
>
	<div class="px-6 py-4 border-b border-[var(--color-border)] flex items-start justify-between gap-4 shrink-0">
		<div class="min-w-0">
			<h1 id={titleId} class="text-base font-medium text-[var(--color-fg)] leading-6">
				{title}
			</h1>
			{#if description}
				<p class="text-sm text-[var(--color-fg-secondary)] mt-0.5 leading-5">
					{description}
				</p>
			{/if}
		</div>
		<button
			type="button"
			onclick={() => dialogEl?.close()}
			class="h-8 w-8 inline-flex items-center justify-center rounded-lg text-[var(--color-fg-muted)] hover:text-[var(--color-fg)] hover:bg-[var(--color-hover)] transition-colors duration-150 cursor-pointer shrink-0 -mr-2 -mt-1"
			aria-label="Close"
		>
			<X size={16} strokeWidth={1.5} />
		</button>
	</div>

	<div class="p-6 overflow-y-auto flex-1 text-sm">
		{@render children?.()}
	</div>

	{#if footer}
		<div class="px-6 py-4 border-t border-[var(--color-border)] bg-[var(--color-canvas)] flex items-center justify-end gap-2 shrink-0">
			{@render footer()}
		</div>
	{/if}
</dialog>
