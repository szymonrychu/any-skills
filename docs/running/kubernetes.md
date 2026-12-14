# Kubernetes via the chart

[`charts/any-skills`](../../charts/any-skills) deploys one `any-skills serve`: Deployment, Service, ConfigMap with the YAML config, optional Ingress and SQLite volume. The chart never holds secret values: it references Secrets you create (`secretEnv` in its values).

The chart defaults to `insecure: false` and the server refuses a non-loopback listen without OIDC, so set `config.auth.oidc.issuer`; with the bare defaults the chart renders but the pod exits at start. `insecure: true` is for a private trial only.

Create the database Secret, then install from the OCI registry (chart version and image tag both equal the release):

```sh
kubectl create secret generic any-skills-db --from-literal=url='postgres://anyskills:CHANGE_ME@db.example.com:5432/anyskills?sslmode=require'
helm install any-skills oci://ghcr.io/szymonrychu/charts/any-skills --version 0.1.0 \
  --set database.driver=postgres --set secretEnv.databaseUrl.secretName=any-skills-db \
  --set config.auth.oidc.issuer=https://id.example.com/realms/main
```

From a checkout use `charts/any-skills` and `--set image.tag=0.1.0`. A quick look without an ingress: `kubectl port-forward svc/any-skills 8080:8080`, then `curl -s http://127.0.0.1:8080/readyz`. `mise run check:chart` lints and renders the chart in CI. Every value is documented in [`values.yaml`](../../charts/any-skills/values.yaml).
