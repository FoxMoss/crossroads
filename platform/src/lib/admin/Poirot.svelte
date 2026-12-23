<script>
	// Admin tab: send every project's Lapse timelapses to Poirot for
	// processing (POST /api/admin/poirot/lapses, backend/api/poirot.go).
	import { api } from '../api.js';

	let busy = $state(false);
	let msg = $state(null);

	async function sendAll() {
		if (!confirm('Send every project\'s Lapse timelapses to Poirot? This asks Lapse about all public and linked timelapses and sends their playback URLs to Poirot.')) return;
		busy = true;
		msg = null;
		try {
			const res = await api('POST', '/admin/poirot/lapses');
			const lapses = `${res.lapses.toLocaleString()} lapse${res.lapses === 1 ? '' : 's'}`;
			msg = res.failed
				? { tone: 'warn', text: `Sent ${lapses} to Poirot. ${res.failed} Lapse lookup${res.failed === 1 ? '' : 's'} failed.` }
				: { tone: 'good', text: `Sent ${lapses} to Poirot.` };
		} catch (e) {
			msg = { tone: 'warn', text: e.message };
		} finally {
			busy = false;
		}
	}
</script>

<section class="card stack-sm">
	<h3>Poirot</h3>
	<p class="small muted">
		Sends every project's Lapse timelapses to Poirot for processing: public timelapses on each project's Hackatime projects, and every timelapse linked to a project.
	</p>
	<div class="row">
		<button class="btn primary" disabled={busy} onclick={sendAll}>
			{busy ? 'Sending…' : 'Send all lapses to Poirot'}
		</button>
	</div>
	{#if msg}<p class="callout {msg.tone} small" role="status">{msg.text}</p>{/if}
</section>
