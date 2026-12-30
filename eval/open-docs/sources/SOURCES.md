**English** | [中文](SOURCES.zh-CN.md)

# Sources

Public documentation snapshots for the open-docs v1 corpus.
Reproduce with `./fetch.sh`; verify integrity with `sha256sum -c SHA256SUMS`.
Content files are the only corpus inputs; LICENSE files are provenance, not corpus.

## helm/

- Upstream: https://github.com/helm/helm-www
- Pinned: HELM_SHA=25911ba879bbdc9f5329a2b185d5aa92127290a3
- License: Apache-2.0 (LICENSE)

| file | bytes | sha256 |
|---|---|---|
| best-practices-conventions.md | 2143 | `5867f0a35f327ecbc87133fac453df8d2fa4ede0c97b5b7de93a17a07f0fb7a3` |
| charts-hooks.md | 9300 | `757184d18ff6989e89cc9fafe4f4d71590d50837afa8f386cc062e2b6749c419` |
| introduction.md | 5907 | `ceec9c236665b01b2c40898a537fdef27b1818962c8079cdc26cb607f9b9a1aa` |
| quickstart.md | 4426 | `ddec87d4c887a3cf4534572c7e78b0702bbaad73c3d29698071ed538dcb080ad` |
| rbac.md | 8910 | `2ecc23d4f0f0745808d7bea8d2ae899ea808bf1c532f2c06f3d6ffe8db9d6feb` |
| template-getting-started.md | 8503 | `428d3402cf15e37ccf7ae9300270c95b8cc661f67ff0689c8975d4269fc2e0ac` |

## kubernetes/

- Upstream: https://github.com/kubernetes/website
- Pinned: K8S_SHA=1269222d2d507cba197ea3873d0ad106123d7fcf
- License: CC BY 4.0 (documentation content, see LICENSE); repo code Apache-2.0 (LICENSE.repo)

| file | bytes | sha256 |
|---|---|---|
| configmap.md | 12932 | `2e3860f6aeb7d86e6d2dd8f32493dbc1d52ce1c54606cb08455107b297a63a2a` |
| daemonset.md | 14881 | `31027b1dd7994cb351332030c0a97c62ae6c33419fef3e2dd18dd679e7c7a84c` |
| deployment.md | 67783 | `3316e8b6e1a5a01cdbefe12f908162d556f10aeb31223889d577204a8be6f6c7` |
| dns-pod-service.md | 15166 | `29dad6c4a41b72ee310938f10902761877eebe38f5bd548172413b2a4801a568` |
| ingress.md | 29041 | `7ecaed3ded423e38cedc74feb30a5a1f03e9053d6774c47529d8a1a9261a27f5` |
| job.md | 73388 | `fa1888472874bc4dd2ab3c355e4bc7fc132340defb24115c76681616ac710c27` |
| kube-scheduler.md | 4917 | `a3289ad80b90623b2aa9c37aeefb683699cca0cbe09ba694ceb47d4f13a560c3` |
| kubectl-quick-reference.md | 25496 | `26be2bc44e26accc738c1bc689a3f372d1582de9d61a01b545ed1abfaef16056` |
| persistent-volumes.md | 51320 | `4f955d92058610b4e96825f7f000ab704491e6010d8690df638729d365f1dd5d` |
| pods.md | 28220 | `f9b924b3918864e6eff1f2768eb781793f93b6e8412331d06fe55e0cd2f0f478` |
| probes.md | 16151 | `1c1c02ecee1c125bc8d963aa5a73ca07624d3172b8cb1f02f92b7e529d9e8df7` |
| rbac.md | 47888 | `b120961b770f1cf2a5bd234a415b88c3676eae5a9ee21f4d3eaa62687fd7e88d` |
| secret.md | 32933 | `bbec3d86b20eb8999e31c5abf311649fb648bace1e758730aaafd65a138253f9` |
| service.md | 46797 | `27f1b1597aacbebce496b3f7d35318b894c1258882286f6483638392d9383260` |
| statefulset.md | 27464 | `0a977a0fd278d02b3b377495a2d0bdbcfae122b125d3bab383bd6498b23b4bf4` |

## postgresql/

- Upstream: https://www.postgresql.org/docs/18/ (HTML, converted to GFM with pandoc)
- Pinned: PG_VERSION=18, PG_COPYRIGHT_TAG=REL_18_1
- License: PostgreSQL License (LICENSE = upstream COPYRIGHT)

| file | bytes | sha256 |
|---|---|---|
| backup.md | 1598 | `8259ac788489e970062c1d7608472d5dd0771b65d3bcf16dce0e201eb612c75b` |
| config-setting.md | 14770 | `896eaff198fbc14dec2f2b51add2758a4c2ae606bedf7077982d8e0cc9c75614` |
| ddl-constraints.md | 24618 | `729242ddb1d30a25b6fc53c20b33cfeda4571e32b4021e1caf4432999eb385e5` |
| indexes.md | 1325 | `01ba095e7ec23dfba5ca8c468c9c8f587cf0d0693accb359f75187cd3416685f` |
| tutorial-join.md | 6250 | `c04245c823ef2c5cb5d0854963b1790764e52b6d0ae402fa5743b94b8f0e22a3` |
| tutorial-select.md | 3971 | `518df5446c27a161e4b266da61ea931aed249cb2975f0c3df3c6440e1180ec5d` |
| tutorial-start.md | 259 | `5c805748ede9107d55748e062f75213440300203481abd553c4445449f965b2d` |
| tutorial-update.md | 694 | `36a0b18c83780f06f3b72a941b76f0c2dfe9d02240baf5a46548918d8008f391` |

## prometheus/

- Upstream: https://github.com/prometheus/docs + https://github.com/prometheus/prometheus
- Pinned: PROM_DOCS_SHA=2397028e2a89442aa38efd02d61b3c7cdff32b96, PROM_SHA=6aea7b8faf8afab2bc49c1466eb2978a8523ca48
- License: Apache-2.0 (LICENSE)

| file | bytes | sha256 |
|---|---|---|
| alerting-practices.md | 3419 | `2df77104b4764de91fb3792ee81db29e54dd50db301b669eca4d0591da409786` |
| alerting-rules.md | 5212 | `7dc484757a0976a23ae4f36cbca713d3d7c0a0fc863d45379b597fc2606f76df` |
| data-model.md | 3643 | `03d8b2c8441c12daadad073fbc5ed527d3e36030d39fa62dfa17368ff701d6d2` |
| jobs-and-instances.md | 2639 | `8317c1f394807ee813e19e7df8754b6b6eef9b866bf5521267a1f74475408317` |
| metric-types.md | 9561 | `16989357da267c36128e862a540317edf36306da347687bd6ff849873acde57d` |
| overview.md | 4946 | `3a81c52cf33aaa4a2a92fe6c436a260dd29c1261700ea9e7d0fb68614c0be648` |
| querying-basics.md | 27077 | `c918cc042050e8458372d9df468e9cacf9a98018b877851692557743164bf3f3` |
| querying-functions.md | 49565 | `cba8efd1b06a8fa8c5ef4e2eb1ed5e9a8b7cb0837903baa057ae455e3f314fc2` |
| querying-operators.md | 28058 | `465695d0a40ee7616aab48689e79850a638020830d0be54ab1351f201a9c6949` |
| recording-rules.md | 6763 | `e9dafdfee281e9196e77f7aae7fb8d20674bdc0205a4053a064b1f55c726c919` |
