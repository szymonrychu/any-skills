# Kubernetes via the chart

[`charts/any-sdd`](../../charts/any-sdd) deploys one `any-sdd serve`: Deployment, Service, ConfigMap with the YAML config, optional Ingress and SQLite volume. The chart never holds secret values: it references Secrets you create (`secretEnv` in its values).

The chart defaults to `insecure: false` and the server refuses a non-loopback listen without OIDC, so set `config.auth.oidc.issuer`; with the bare defaults the chart renders but the pod exits at start. `insecure: true` is for a private trial only.

Create the database Secret, then install from the OCI registry (chart version and image tag both equal the release):

```sh
kubectl create secret generic any-sdd-db --from-literal=url='postgres://anysdd:CHANGE_ME@db.example.com:5432/anysdd?sslmode=require'
helm install any-sdd oci://ghcr.io/szymonrychu/charts/any-sdd --version 0.1.0 \
  --set database.driver=postgres --set secretEnv.databaseUrl.secretName=any-sdd-db \
  --set config.auth.oidc.issuer=https://id.example.com/realms/main
```

From a checkout use `charts/any-sdd` and `--set image.tag=0.1.0`. A quick look without an ingress: `kubectl port-forward svc/any-sdd 8080:8080`, then `curl -s http://127.0.0.1:8080/readyz`. `mise run check:chart` lints and renders the chart in CI. Every value is documented in [`values.yaml`](../../charts/any-sdd/values.yaml).
