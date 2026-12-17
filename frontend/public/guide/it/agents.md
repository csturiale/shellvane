# Agenti AI {#top}

Gli agenti AI che supportano MCP (Model Context Protocol) possono usare gli host che tieni in Shellvane: elencano gli host che apri loro e chiedono di eseguire comandi, e tu approvi ogni comando in Shellvane. L'agente non vede mai password, chiavi o jump host: i comandi vengono eseguiti con la connessione dell'host, come se lo aprissi tu.

Nulla è aperto finché non lo scegli: gli agenti sono disattivati in partenza, e così ogni host.

## Attivare gli agenti {#enable}

1. In **Impostazioni › Agenti AI**, spunta **Permetti agli agenti AI di usare Shellvane**.
2. Aggiungi Shellvane all'agente come server MCP locale ("stdio") che esegue il comando `shellvane-cli mcp`. Gli agenti configurati con un file JSON vogliono:

   `{"mcpServers": {"shellvane": {"command": "shellvane-cli", "args": ["mcp"]}}}`
3. Scegli gli host (sotto).

Shellvane deve essere in esecuzione: `shellvane-cli mcp` passa ogni richiesta all'app aperta.

## Scegliere gli host {#hosts}

Quando modifichi un gruppo o un host, **Agenti AI** (in **Avanzate**) dice se gli agenti possono usarlo: **Consentito** o **Non consentito**. Come le altre opzioni, un host eredita dai suoi gruppi; un host che nessun gruppo consente non è aperto. Una scelta comune: consentire i gruppi di test (`shop-qat`), lasciare chiusa la produzione.

Gli agenti vedono di ogni host aperto nome, indirizzo, gruppo, tag e note: le note sono il posto giusto per ciò che un agente deve sapere ("log di nginx in /var/log/nginx").

## Approvare i comandi {#approve}

Ogni comando che un agente chiede di eseguire apre una finestra in Shellvane con l'agente, l'host e il suo gruppo, il comando e il motivo dato dall'agente. **Esegui** lo esegue una volta; **Rifiuta** o Esc lo rifiuta. Un comando che corrisponde all'elenco dei comandi pericolosi (**Impostazioni › Broadcast**) è segnato in rosso. Senza risposta entro due minuti, il comando è rifiutato. Quando Shellvane non è in primo piano, una notifica di sistema ti avvisa che un agente attende.

I comandi approvati vengono eseguiti senza terminale, come i passi dei runbook: niente richieste, niente programmi interattivi, al massimo 64 KB di output restituiti all'agente, fermati dopo 60 secondi a meno che l'agente non chieda di più (al massimo 10 minuti).

Non esiste "consenti sempre": ogni comando viene chiesto.

## Cosa può fare l'agente {#tools}

- **list_hosts**: gli host aperti agli agenti;
- **run_command**: eseguire un comando su uno di essi, dopo la tua approvazione;
- **list_snippets**: i tuoi snippet, così l'agente segue i tuoi comandi abituali.

## Audit {#audit}

Ogni comando approvato (`agent.exec`, con il suo codice di uscita) e ogni comando rifiutato (`agent.denied`) è in **Automazione › Log di audit**, con il nome dell'agente.
