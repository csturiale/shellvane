package environments

// GeneratorPreset is a built-in model to generate environments from when
// none exists yet: the usual setups, with made-up example values in the
// first row. Its ID names it in the interface (the name and description
// shown are translated there).
type GeneratorPreset struct {
	ID        string    `json:"id"`
	Generator Generator `json:"generator"`
	// Name and Description, for a model not built in (a plugin's): shown
	// as they are. Built-in ones are translated by ID.
	Name        string `json:"name,omitempty"`
	Description string `json:"description,omitempty"`
	// Source is the plugin that brings it ("" when built in).
	Source string `json:"source,omitempty"`
}

// Parameters shared by the presets reached through a jump host: its name,
// address and the local port of the SOCKS tunnel through it.
var jumpParams = []string{"jumpHost", "jumpAddress", "port"}

func jumpRow(row map[string]string) map[string]string {
	out := map[string]string{"jumpHost": "bastion-shop-prd", "jumpAddress": "10.0.0.12", "port": "10900"}
	for k, v := range row {
		out[k] = v
	}
	return out
}

const presetSocks = "{{jumpHost}} SOCKS {{port}}"

// kubeThroughJump is a cluster reached by local kubectl through a SOCKS
// tunnel on the jump host, the context written by prepare after login.
func kubeThroughJump(name, check, login, prepare, context string, private bool, params []string, row map[string]string) Generator {
	return Generator{
		Name: name,
		Template: Environment{
			Name:      name,
			Login:     LocalLogin{Check: check, Login: login, Prepare: prepare, PrivateBrowser: private},
			TunnelIDs: []string{presetSocks},
			LocalKube: LocalKube{Context: context, TunnelID: presetSocks, Terminals: 1},
		},
		Params: append(params, jumpParams...),
		Rows:   []map[string]string{jumpRow(row)},
		Tunnel: &GeneratorTunnel{Host: "{{jumpHost}}", Port: "{{port}}", Name: presetSocks},
		Host:   &GeneratorHost{Name: "{{jumpHost}}", Address: "{{jumpAddress}}"},
	}
}

// Presets are the built-in models.
func Presets() []GeneratorPreset {
	return []GeneratorPreset{
		{ID: "gke", Generator: kubeThroughJump("GKE {{project}} {{stage}}",
			"gcloud auth print-access-token", "gcloud auth login --update-adc",
			"gcloud container clusters get-credentials {{cluster}} --region {{region}} --project {{project}}",
			"gke_{{project}}_{{region}}_{{cluster}}", true,
			[]string{"stage", "project", "region", "cluster"},
			map[string]string{"stage": "prd", "project": "shop-prd", "region": "europe-west1", "cluster": "shop-prd-gke"})},
		{ID: "eks", Generator: kubeThroughJump("EKS {{cluster}} {{stage}}",
			"aws sts get-caller-identity --profile {{profile}}", "aws sso login --profile {{profile}}",
			"aws eks update-kubeconfig --name {{cluster}} --region {{region}} --profile {{profile}} --alias {{cluster}}",
			"{{cluster}}", false,
			[]string{"stage", "profile", "region", "cluster"},
			map[string]string{"stage": "prd", "profile": "shop-prd", "region": "eu-west-1", "cluster": "shop-prd-eks"})},
		{ID: "aks", Generator: kubeThroughJump("AKS {{cluster}} {{stage}}",
			"az account show", "az login",
			"az aks get-credentials --subscription {{subscription}} --resource-group {{group}} --name {{cluster}} --overwrite-existing",
			"{{cluster}}", true,
			[]string{"stage", "subscription", "group", "cluster"},
			map[string]string{"stage": "prd", "subscription": "shop-prd", "group": "shop-prd-rg", "cluster": "shop-prd-aks"})},
		{ID: "kube", Generator: kubeThroughJump("Kubernetes {{context}}",
			"", "", "", "{{context}}", false,
			[]string{"context"},
			map[string]string{"context": "shop-prd"})},
		{ID: "server", Generator: Generator{
			Name: "{{server}}",
			Template: Environment{
				Name:   "{{server}}",
				Remote: Remote{HostID: "{{server}}", Terminal: true},
			},
			Params: []string{"server", "address", "user"},
			Rows:   []map[string]string{{"server": "pay-qat-app", "address": "10.0.0.12", "user": "alice"}},
			Host:   &GeneratorHost{Name: "{{server}}", Address: "{{address}}", User: "{{user}}"},
		}},
	}
}
