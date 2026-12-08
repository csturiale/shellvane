# Plugin {#top}

I plugin portano dentro gli host dai sistemi che già li conoscono: cloud, Kubernetes, gestione della configurazione, virtualizzazione e strumenti di inventario. Si configurano una volta; ogni **Aggiorna host** allinea un gruppo di host con la sorgente. Altri plugin aggiungono [pannelli](shellvane:topic/plugins#panels) agli host connessi.

[Apri Plugin](shellvane:view/plugins)

## Installare {#install}

Niente gira finché non lo installi. La vista Plugin elenca:

- i plugin **inclusi in Shellvane**: **Installa** ne abilita uno, **Disinstalla** lo disabilita di nuovo (prima elimina le sue configurazioni);
- lo **store**: plugin pubblicati a un indirizzo (per default `https://shellvane.com/plugins/index.json`; si può impostare qualsiasi altro store). **Installa** scarica il pacchetto, ne verifica lo SHA-256 con quello dello store e lo installa; **Aggiorna** compare quando lo store ha una versione più recente;
- **Scegli uno .zip…** installa lo `.zip` di un plugin (con un `plugin.json`) scelto con il selettore di file, ad esempio uno condiviso da qualcuno o scritto da te; **Installa da file** accetta un percorso scritto a mano, anche di una cartella di plugin mentre lo scrivi.

Il **+** accanto al titolo riporta a questo catalogo, all'altezza dello store.

I plugin esterni girano su questo computer con i tuoi permessi, come i tuoi script: installa solo quelli di cui ti fidi.

## Plugin disponibili {#list}

| Plugin | Legge | Serve |
| --- | --- | --- |
| AWS EC2 | istanze in esecuzione, raggruppate per regione; i tag diventano tag | CLI `aws` (profili e SSO) |
| Google Cloud Compute | istanze in esecuzione di un progetto, per zona; le label diventano tag | `gcloud` |
| Azure VMs | VM in esecuzione, per resource group | `az` |
| Kubernetes nodes | i nodi di un contesto, con i loro ruoli | `kubectl` |
| Ansible inventory | inventari statici o dinamici, mantenendo l'albero dei gruppi, `ansible_host`, `ansible_user`, `ansible_port` | `ansible-inventory` |
| Terraform state | macchine di AWS, Google, Azure, DigitalOcean, Hetzner, Linode, Vultr | `terraform` |
| Proxmox VE | VM e container in esecuzione, per nodo, indirizzi dal guest agent | un token API |
| NetBox | dispositivi e VM con un IP primario, per sito o cluster, con un filtro opzionale | un token API |

Se manca lo strumento richiesto il plugin lo segnala; gli strumenti installati con Homebrew o in `~/.local/bin` vengono trovati anche su macOS (Shellvane legge il `PATH` della shell di login).

## Configura e aggiorna {#setup}

1. Clicca **+** e scegli un plugin. Dagli un nome: lo stesso plugin si può aggiungere più volte, ad esempio per due profili AWS.
2. Compila le impostazioni. **Indirizzo** sceglie l'indirizzo pubblico o privato; **Utente SSH** viene impostato su ogni host.
3. **Aggiorna host** salva e riempie il gruppo con il nome del plugin, con sottogruppi per regione, zona, nodo o sito.

Un aggiornamento allinea nome, indirizzo, utente e porta dalla sorgente, aggiunge le nuove macchine e rimuove quelle sparite. Ciò che cambi sugli host resta: preferiti, chiavi, colori, jump host e ogni altra impostazione. Eliminando il plugin i suoi host restano come host normali.

## Segreti {#secrets}

I token API sono conservati nel [vault](shellvane:topic/vault), mai nelle impostazioni: il vault deve essere sbloccato per salvarli o usarli. Lascia vuoto un campo segreto per mantenere il valore salvato. Per un server Proxmox con certificato autofirmato incolla la sua **impronta** SHA-256: viene accettato solo quel certificato.

## Docker, servizi e log {#panels}

Una volta installati, su un host connesso il pulsante a puzzle nell'intestazione del pannello (o **Docker, servizi e log** nel menu del pannello) apre pannelli che usano la stessa connessione SSH, senza installare nulla sul server:

- **Docker**: i container, prima quelli in esecuzione, con **Log** e **Shell** (aperti in un nuovo pannello), **Avvia**, **Ferma** e **Riavvia** (chiedendo conferma).
- **systemd**: servizi falliti e in esecuzione, con **Stato** e **Journal** in un nuovo pannello, e **Avvia**, **Ferma**, **Riavvia** digitati lì con `sudo`, che può così chiedere la password.
- **Log**: gli errori recenti dal journal (o da `/var/log/syslog`, `/var/log/messages`) e **Segui il log** in un nuovo pannello.

Il filtro restringe le righe. I nomi di container e unità vengono controllati prima di finire in un comando.

## Credenziali da un broker {#credentials}

I plugin di credenziali forniscono l'accesso a ogni connessione, così non si conservano password o chiavi a lunga durata. Installane e configurane uno, poi sceglilo nelle opzioni avanzate dell'host o del gruppo in **Credenziali da un plugin o da un team** (i gruppi lo passano ai loro host).

- **HashiCorp Vault**: con un **ruolo SSH**, Shellvane crea una nuova chiave a ogni connessione e il motore SSH di Vault la firma (il certificato vale per l'utente dell'host); con un **percorso KV** (es. `secret/data/ssh/{{host}}`) legge `password` (e `username`) dal segreto. Il token è conservato nel vault di Shellvane; sono supportati i namespace Enterprise e un certificato fissato.
- **CyberArk** (Privileged Access Manager): con un **ID applicazione**, Shellvane chiede l'account al **Central Credential Provider** (`/AIMWebService`), per nome (**Object**, es. `{{host}}-{{user}}`) o per indirizzo e utente dell'host, eventualmente in una **Safe**; se il provider lo richiede invia un **certificato client** con la sua chiave (file PEM). Senza ID applicazione accede al **PVWA** con il tuo **utente e password CyberArk** (autenticazione CyberArk, LDAP, RADIUS o Windows; la password resta nel vault di Shellvane, quindi crea prima il vault: senza, la password non può essere salvata), trova l'account con indirizzo e utente dell'host, ne recupera password o chiave SSH con il **motivo** impostato. **MFA**: con una notifica push dell'authenticator (RADIUS) la connessione attende fino a due minuti che tu la approvi sul telefono; quando il PVWA chiede un codice, Shellvane te lo chiede durante la connessione (oppure, con **Codice** impostato su `append`, insieme alla password, unito dal separatore, `,` per default). Connessioni e ambienti che ne hanno bisogno nello stesso momento (una finestra ripristinata) condividono un solo accesso. La sessione PVWA resta poi in memoria e viene riusata, così l'MFA è chiesto una volta e non a ogni connessione, finché il PVWA non la chiude o resta inutilizzata per 15 minuti; non viene mai salvata. Con l'autenticazione **SAML** o **OIDC** (Entra ID, Okta, CyberArk Identity…) in Shellvane non si imposta né utente né password: alla prima connessione si apre una finestra sulla pagina di accesso del PVWA (`/PasswordVault/v10/logon/saml` o `…/oidc`, oppure la **Pagina di accesso** impostata); accedi lì con l'account aziendale e il suo MFA (il codice o l'approvazione dell'authenticator) e la finestra si chiude da sola. Prima che la finestra si apra, i cookie e i dati che tiene per il sito del PVWA vengono dimenticati (su macOS e Windows), così una sessione web lasciata da un accesso precedente non la porta dritta alla web app; quelli del provider di identità restano, quindi lì il nuovo accesso è rapido. Se il PVWA apre la sua web app invece di rispondere con una sessione (ignora la richiesta per l'API), la finestra si chiude dopo circa 20 secondi e l'errore lo dice: imposta l'accesso su `browser` e invia la sessione con il bookmarklet. Per non digitare ogni volta l'account aziendale, imposta **Utente della pagina di accesso** e **Password della pagina di accesso** (custodita nel vault): la finestra li compila, solo su pagine https dell'host del PVWA, della pagina di accesso e delle pagine di accesso di Microsoft Entra ID e Google (`login.microsoftonline.com`, `login.microsoft.com`, `accounts.google.com`, compilate senza elencarle) e degli host elencati in **Compila anche su questi host** (un provider di identità con un host per azienda, come Okta o CyberArk Identity, es. `login.example.com`); il pulsante di accesso e l'MFA restano a te. Quando una pagina di accesso non viene compilata, il log dell'app dice su quale host era. La pagina di accesso invia lei stessa la risposta SAML al PVWA chiedendo una sessione API (`apiUse`), così il PVWA la riceve con i suoi cookie e con il certificato del dispositivo; Shellvane prende il token di sessione che il PVWA risponde, nascondendo la finestra appena lo mostra mentre il token viene verificato; se l'API del PVWA non risponde entro 30 secondi l'accesso si ferma e lo dice: di solito macOS che aspetta che tu consenta l'uso della chiave del certificato o scelga un certificato (l'app viene in primo piano per questo), oppure un proxy o una VPN che l'app non attraversa (oppure, se mostra l'app web, la sessione dell'app web dopo che il PVWA l'ha accettata). Se il PVWA rifiuta, la finestra si chiude e l'errore riporta il messaggio del PVWA (ad esempio *PASWS035E*); quella sessione viene poi riusata come le altre. **Certificati client**: quando una pagina di accesso chiede un certificato, la finestra di accesso risponde come un browser: con l'unico certificato accettato dal sito, oppure con quello che scegli nella finestra di sistema quando ne corrispondono più di uno (ricordato per quel sito finché l'app è aperta). Su un Mac registrato in Intune è così che Microsoft Entra riconosce il dispositivo, quindi l'accesso condizionale che richiede un dispositivo registrato la lascia passare; macOS chiede se Shellvane può usare la chiave: scegli **Consenti sempre**, e le connessioni al PVWA restano aperte e vengono riusate, così non viene chiesto a ogni accesso. macOS tiene quella scelta per una build firmata dell'app: una build firmata ad hoc (come quelle di sviluppo) lo richiede dopo ogni ricompilazione; imposta `SHELLVANE_SIGN_IDENTITY` su un certificato di firma del codice del tuo Mac (Accesso Portachiavi › Assistente Certificato › Crea un certificato, tipo Firma del codice) per firmare le build con quello. Anche le chiamate di Shellvane al PVWA (lo scambio SAML, la ricerca dell'account) rispondono con un certificato quando il PVWA lo chiede: sul Mac con quello scelto nella finestra di accesso, firmando con la chiave del portachiavi; su Windows con quello dell'archivio Personale accettato dal PVWA (la scelta di sistema quando ne corrispondono più di uno), firmando dove Windows tiene la chiave (TPM, smart card), quindi Windows può chiedere il PIN della smart card. Se il PVWA rifiuta la risposta SAML la finestra si chiude e l'errore ne mostra il motivo (*SAML exchange: …*). Su Windows il WebView mostra da solo la scelta di sistema. **Accesso condizionale**: quando l'azienda permette l'accesso solo dai browser gestiti, la finestra mostra “You cannot access this right now”; imposta **Accesso SAML/OIDC in** su `browser` (il tuo browser predefinito, la scelta abituale se già accede all'azienda), oppure su un browser per nome che l'azienda riconosce: `safari`, `edge`, `chrome`, `firefox`, `brave`. L'errore 53003 con *Device state: Unregistered* in **More details** è questo caso. La pagina di accesso del PVWA si apre allora in quel browser: accedi lì e, quando l'app web del PVWA è aperta, clicca il segnalibro **Shellvane: sessione del vault** (Impostazioni › Login degli ambienti, trascinalo nella barra dei preferiti). Invia a Shellvane la sessione che la pagina tiene; Shellvane la prende solo mentre aspetta questo accesso e la tiene in memoria come le altre. Gli account con doppio controllo o ticket vanno prima approvati in CyberArk. **Prova l'accesso** nella configurazione la salva e accede solo con quella, come farebbe una connessione (la finestra di accesso per SAML e OIDC), e verifica la sessione sull'API del PVWA: un modo per controllare le impostazioni senza ambienti né host. La sessione resta poi per le connessioni che seguono; un errore ne mostra il motivo, e una finestra di accesso chiusa senza sessione dice cosa ha visto.
- **CyberArk Conjur** (Open Source, Enterprise/Secrets Manager, Cloud): Shellvane si autentica con il **login** (`host/…` o un utente) e la sua **API key** (conservata nel vault; si può impostare un altro **autenticatore**, es. `authn-ldap/service`), poi legge la **variabile della chiave privata** o **della password** dell'host e, se impostata, quella **dell'utente**, es. `ssh/{{host}}/password`.
- **Teleport**: dopo `tsh login`, Shellvane usa certificato e chiave del profilo e si connette attraverso `tsh proxy ssh`, sulla porta dei nodi (di solito 3022). Se non hai fatto il login, l'errore indica quale `tsh login` eseguire.
- **Boundary**: Shellvane autorizza una sessione sul target, usa le credenziali fornite da Boundary (utente e password, o una chiave) e si connette attraverso `boundary connect` (serve `nc`).

Se il token del plugin è in un vault bloccato, Shellvane apre prima il vault (portachiavi, Touch ID o password principale). Anche i plugin esterni possono fornire accessi, con `credentials.get`.

## Scrivere un plugin {#write}

Un plugin è una cartella con un `plugin.json` e un programma in qualsiasi linguaggio:

```json
{
  "id": "disk-usage", "name": "Disk usage", "version": "1.0.0",
  "description": "Filesystem dell'host.",
  "protocol": 1,
  "command": ["python3", "main.py"],
  "capabilities": ["panel", "actions"],
  "settings": [{ "key": "token", "label": "Token API", "secret": true, "required": true }]
}
```

Shellvane avvia `command` nella cartella del plugin a ogni chiamata e scrive una richiesta JSON-RPC 2.0 sul suo standard input; il plugin scrive la risposta sullo standard output, un messaggio JSON per riga, ed esce. Il plugin riceve solo le variabili d'ambiente di base (`PATH`, `HOME`, lingua, cartelle temporanee e di sistema, proxy): elenca in `env` le altre che gli servono (per esempio `["AWS_PROFILE", "KUBECONFIG"]`, oppure `"AWS_*"` per un prefisso), così i socket degli agent e le credenziali cloud non gli arrivano senza che li chieda. Le impostazioni `secret` sono conservate nel vault e passate in `params.settings`; un'impostazione con `"kind": "file"` o `"kind": "folder"` (un percorso sul computer dell'utente) ha un pulsante **Sfoglia…** che apre la finestra di scelta del sistema.

| Metodo | Parametri | Risultato |
| --- | --- | --- |
| `inventory.list` | `settings` | `{"hosts": [{"key", "name", "hostname", "port", "user", "group": [], "tags": [], "notes"}]}` |
| `panel.render` | `settings`, `target` | `{"title", "tables": [{"title", "columns", "rows", "actions"}], "text"}` |
| `actions.list` | `settings`, `target` | `{"actions": [{"id", "label", "confirm"}]}` |
| `actions.run` | `settings`, `target`, `action`, `item` | `{"output"}`, oppure `{"command"}` da digitare in un nuovo terminale sull'host |
| `credentials.get` | `settings`, `target` | `{"password"}`, oppure `{"privateKey", "certificate"}` |

Mentre lavora, un pannello o un'azione può chiedere a Shellvane di eseguire un comando sull'host attraverso la connessione esistente: scrive `{"jsonrpc":"2.0","id":"x","method":"host.exec","params":{"command":"df -h"}}` e legge `{"id":"x","result":{"output":"…","code":0}}`. I plugin non ottengono mai un accesso SSH proprio. Una chiamata che dura più di due minuti viene fermata; una risposta di errore (`{"error":{"code":1,"message":"…"}}`) viene mostrata all'utente.

Il repository contiene un esempio completo in `examples/plugins/disk-usage`, e `scripts/plugin-index.sh` impacchetta i plugin e scrive un indice di store (`{"plugins":[{"id","name","version","description","url","sha256",…}]}`) da pubblicare su qualsiasi server HTTPS.

## Modelli d'ambiente {#environment-models}

Un plugin può portare modelli per il [generatore di ambienti](shellvane:topic/environments#generator): compaiono sotto **Un modello pronto**, accanto a quelli integrati, con il nome del plugin. Un plugin può portare solo modelli, senza comando né capacità:

```json
{
  "id": "environment-models", "name": "Environment models", "version": "1.0.0",
  "description": "DigitalOcean Kubernetes behind a jump host, and k3s servers.",
  "protocol": 1,
  "environmentModels": ["models/doks.yaml", "models/k3s.yaml"]
}
```

Ogni file (`.yaml`, nella cartella del plugin, al massimo 256 KB) è un modello come lo scrive **Copia come modello** nel pannello Ambienti: i parametri, una riga d'esempio, il tunnel SOCKS e il jump host creati per ogni riga, e l'ambiente con i `{{parametri}}` dove vanno i valori di una riga (host, tunnel e configurazioni dei plugin per nome, come li scrive un'esportazione):

```yaml
shellvaneModel: 1
id: doks
name: DigitalOcean Kubernetes behind a jump host
description: doctl login, kubeconfig save, local kubectl through a SOCKS tunnel.
params: [stage, region, cluster, jumpHost, jumpAddress, port]
example: { stage: prd, region: fra1, cluster: shop-prd, jumpHost: bastion-shop-prd, jumpAddress: 10.0.0.12, port: "10900" }
tunnel: { host: "{{jumpHost}}", port: "{{port}}", name: "{{jumpHost}} SOCKS {{port}}" }
host: { name: "{{jumpHost}}", address: "{{jumpAddress}}" }
template:
  name: DOKS {{cluster}} {{stage}}
  login:
    check: doctl account get
    login: doctl auth init
    prepare: doctl kubernetes cluster kubeconfig save {{cluster}}
  tunnels: ["{{jumpHost}} SOCKS {{port}}"]
  localKube: { context: "do-{{region}}-{{cluster}}", tunnel: "{{jumpHost}} SOCKS {{port}}", terminals: 1 }
```

Il modo più semplice per scriverne uno: crea gli ambienti con il generatore, poi **Copia come modello** sul generatore. La riga d'esempio viene pubblicata con il plugin: mettici valori inventati (`shop-prd`, `bastion-shop-prd`, `10.0.0.12`), mai progetti, host o indirizzi reali. Le variabili dell'ambiente (un'email di accesso, segnata personale) restano variabili, chieste a ognuno. Un modello non valido viene ignorato. Installare un plugin non esegue nulla: ambienti, host e tunnel vengono creati solo quando l'utente li genera, dopo l'anteprima.

Il repository contiene questo esempio in `examples/plugins/environment-models`; lo store mostra quanti modelli porta un plugin.
