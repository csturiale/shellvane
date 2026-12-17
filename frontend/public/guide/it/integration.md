# Riga di comando, link, tray e uso portable {#top}

## Riga di comando {#cli}

`shellvane-cli` lavora sugli stessi dati dell'app:

- `shellvane-cli list` stampa gli host salvati con gruppo e indirizzo (`list --json` per altri programmi);
- `shellvane-cli connect <host>` apre un host salvato (per nome), o `utente@host:porta`, in Shellvane in esecuzione;
- `shellvane-cli connect --ssh <host>` esegue l'`ssh` di sistema per un host salvato nel terminale corrente, con porta, utente, jump host e ProxyCommand, e l'agent di Shellvane quando è attivo;
- `shellvane-cli open ssh://… | sftp://…` apre un link in Shellvane in esecuzione;
- `shellvane-cli tunnel list`, `tunnel up <nome>`, `tunnel down <nome>` gestiscono i tunnel salvati;
- `shellvane-cli import ssh-config [file]` importa `~/.ssh/config`;
- `shellvane-cli terminal [cartella]` apre una shell di questo computer in una cartella (quella corrente) in Shellvane in esecuzione.

La CLI comunica con l'app tramite un socket locale che solo il tuo utente può aprire.

## File in altre app {#file-clients}

I file manager possono mostrare i file dei tuoi host accanto alle cartelle locali tramite Shellvane, con le sue connessioni: jump host, credenziali nel vault e chiavi restano in Shellvane, e l'altra app non li vede mai. Lo fanno con `shellvane-cli files --client <nome app>`, che riceve una richiesta JSON per riga (elenco, creazione di cartelle, rinomina, eliminazione, copia da e verso il computer, con avanzamento) e risponde in JSON.

La prima volta che un'app apre un host, Shellvane chiede: una finestra mostra il nome dell'app, l'host, il suo gruppo e l'indirizzo. **Consenti** permette a quell'app di aprire i file di questo host finché Shellvane resta aperto; **Rifiuta**, Esc o nessuna risposta entro due minuti rifiutano. Un'app raggiunge solo le cartelle che ha aperto, non quelle della finestra di Shellvane né di altre app. Le sue copie compaiono nell'elenco dei trasferimenti e ogni modifica che fa finisce in **Automazione › Registro di audit** con il nome dell'app.

I file manager possono anche aprire un terminale nella loro cartella (`shellvane-cli terminal --client <nome app> <cartella>`): in Shellvane si apre una scheda con una shell di questo computer, e quando nel file manager passi a un'altra cartella la scheda la segue, ma solo mentre la shell aspetta al prompt: non viene scritto nulla in un programma che ci gira (un editor, una build). Chiedendolo di nuovo torna in primo piano la stessa scheda. Su Windows la scheda si apre nella cartella ma non la segue.

## Link ssh:// e sftp:// {#links}

Shellvane gestisce i link `ssh://utente@host:porta` e `sftp://utente@host:porta/percorso` dal browser, dalla documentazione o da altre app. Un link che corrisponde a un host salvato (stesso indirizzo, porta e utente) apre quell'host, con le sue credenziali, jump host e opzioni; altrimenti apre una connessione rapida. I link `sftp://` aprono la cartella in File. Un link cliccato mentre Shellvane è aperto va alla finestra già aperta.

I link `shellvane://procedure` sono creati dal preferito **Invia a Shellvane** e portano una pagina web in Procedure ([Procedure](shellvane:topic/procedures#web)).

## Modalità portable {#portable}

Metti un file vuoto chiamato `shellvane.portable` accanto all'eseguibile di Shellvane (su macOS, accanto a `Shellvane.app`): Shellvane tiene allora tutti i suoi dati in una cartella `ShellvaneData` lì accanto, per esempio su una chiavetta USB. La variabile d'ambiente `SHELLVANE_DATA_DIR` sceglie esplicitamente la cartella dei dati.

## Tray {#tray}

L'icona nella tray elenca gli host recenti (clicca per aprirne uno), i tunnel salvati con un segno di spunta su quelli attivi (clicca per avviarli o fermarli senza aprire una finestra), **Blocca il vault** quando è sbloccato, ed **Esci**.

## Aggiornamenti {#updates}

**Impostazioni → Aggiornamenti** controlla se ci sono nuove versioni (e, se non lo disattivi, lo fa a ogni avvio e ogni 6 ore mentre l'app resta aperta). Quando ne trova una compare un avviso nell'angolo: **Installa** la scarica e la installa, poi propone **Riavvia ora** o **Più tardi** (la nuova versione parte la prossima volta che apri l'app); **Impostazioni** apre Impostazioni → Aggiornamenti, **Ricordamelo domani** lo nasconde per un giorno, **Salta questa versione** fino alla successiva e **Non mostrare questi avvisi** lo disattiva (Impostazioni → Aggiornamenti lo riattiva; la barra di stato mostra comunque la nuova versione). Quando una release è uscita ma il suo pacchetto per il tuo sistema non è ancora pubblicato (arriva entro un'ora), l'avviso lo dice e Shellvane ricontrolla da solo. Vengono proposte solo le release definitive, non le pre-release (`v1.2.0-rc1`); se non ne è ancora pubblicata nessuna, la pagina dice che non c'è nulla da aggiornare. Gli aggiornamenti arrivano dalle release del repository GitHub pubblico del progetto (github.com/csturiale/shellvane), dove ogni release pubblica un manifest firmato con la chiave del progetto; Shellvane installa un aggiornamento solo se quella firma e il checksum del pacchetto sono validi, e conserva la versione precedente fino al successivo avvio. Il controllo comunica a GitHub solo la versione di Shellvane e il sistema (ad esempio `Shellvane/1.2.0 (windows/amd64)`), che è il modo in cui il progetto conta quante copie di ogni versione sono in uso; non c'è nessun identificativo e nulla su di te, sui tuoi host o su come usi l'app. Su macOS viene sostituita l'intera app con quella nuova. Se macOS esegue Shellvane da dove è stato scaricato (usa allora una copia temporanea in sola lettura) o da una cartella in cui non puoi scrivere, sposta prima Shellvane in Applicazioni; fino ad allora usa la pagina della release.

**macOS dice che Shellvane non può essere aperto** ("Apple non può verificare…", *Sposta nel Cestino*): le release non ancora firmate con un Developer ID Apple vengono bloccate alla prima apertura. Apri **Impostazioni di Sistema › Privacy e sicurezza**, scorri fino a Sicurezza e scegli **Apri comunque** per Shellvane (una volta sola), oppure esegui `xattr -dr com.apple.quarantine /Applications/Shellvane.app` nel Terminale.

**Homebrew** (macOS, Apple silicon): `brew tap csturiale/shellvane && brew trust csturiale/shellvane && brew install --cask shellvane && brew install shellvane-cli` installa l'app e la CLI (la CLI anche su Linux). Le versioni recenti di Homebrew caricano un tap di terzi solo dopo `brew trust`; senza, si fermano con "Refusing to load cask … from untrusted tap". Installata così, macOS apre l'app senza l'avviso di sicurezza.

**Una stella su GitHub.** Dopo che Shellvane è stato usato in cinque giorni diversi, un piccolo avviso chiede se vuoi mettere una stella al progetto su GitHub: **Metti una stella su GitHub** apre il repository, **Più tardi** lo chiede di nuovo tra un mese (al massimo due volte), **No, grazie** mai più. Non viene inviato nulla: il conteggio dei giorni resta su questo computer. Lo stesso pulsante è sempre in Impostazioni → Aggiornamenti.

## Rete e proxy {#network}

**Impostazioni › Rete** decide come le richieste di Shellvane raggiungono internet: controllo aggiornamenti, galleria, store dei plugin, statistiche d'uso, sincronizzazione WebDAV e S3 e plugin di credenziali. git (storage dei team e della sincronizzazione) e kubectl usano lo stesso proxy. Le connessioni SSH non cambiano: usano jump host e comandi proxy.

- **Di sistema** (predefinito): le variabili del proxy (`HTTPS_PROXY`, `NO_PROXY`…, anche quelle impostate nella tua shell di login), altrimenti il proxy configurato nelle impostazioni di rete di macOS o Windows. Gli script di configurazione automatica (PAC) non vengono letti: usa **Manuale** con il proxy indicato dal file PAC.
- **Nessuno**: connessioni dirette.
- **Manuale**: l'indirizzo di un proxy (`http://proxy.example.org:8080`, `https://…` o `socks5://…`, con `utente:password@` se serve) e gli host da raggiungere direttamente.

**Verifica connessione** prova gli indirizzi che l'app usa (i download delle release su GitHub per gli aggiornamenti, shellvane.com per la galleria) e dice, per ognuno, se è stato raggiunto, tramite quale proxy, o perché no. Quando un filtro web aziendale (Zscaler, Netskope, Forcepoint…) rifiuta un sito, la verifica lo indica: il proxy funziona, ma il sito non è consentito. Un dominio nuovo viene spesso rifiutato come *non classificato*: l'IT può consentirlo o farlo classificare (Zscaler: Site Review). Gli aggiornamenti richiedono `github.com` e `objects.githubusercontent.com`; galleria, store dei plugin e statistiche d'uso richiedono `shellvane.com`.

## Installazione {#install}

Ogni release è su [shellvane.com/download](https://shellvane.com/download/) e contiene: un installer per Windows (e il solo `shellvane-windows-amd64.exe`), l'app macOS per Mac Apple silicon (M1 o successivi; i Mac Intel non sono supportati) come immagine disco (`.dmg`: trascina Shellvane in Applicazioni) e in uno zip e, per Linux, un `.deb`, un `.rpm` e un AppImage (che si aggiorna da solo). Anche `shellvane-cli` viene pubblicato per ogni sistema. Le release con un suffisso nella versione (`v1.2.0-rc1`) sono pre-release.
