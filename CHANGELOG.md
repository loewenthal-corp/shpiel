# Changelog

## [0.3.5](https://github.com/loewenthal-corp/shpiel/compare/v0.3.4...v0.3.5) (2026-12-29)


### Performance Improvements

* **ci:** reuse Go caches in container builds ([#321](https://github.com/loewenthal-corp/shpiel/issues/321)) ([f1d2948](https://github.com/loewenthal-corp/shpiel/commit/f1d2948a83e42b33862409fc3f7ef63c1d2a83eb))

## [0.3.4](https://github.com/loewenthal-corp/shpiel/compare/v0.3.3...v0.3.4) (2026-12-29)


### Bug Fixes

* **deps:** update module github.com/bmatcuk/doublestar/v4 to v4.10.9 ([#330](https://github.com/loewenthal-corp/shpiel/issues/330)) ([7678fe7](https://github.com/loewenthal-corp/shpiel/commit/7678fe74d0da3d70bddffb1cd8ced779ab9ecbed))
* **deps:** update module github.com/pierrec/lz4/v4 to v4.2.0 ([#310](https://github.com/loewenthal-corp/shpiel/issues/310)) ([24f1474](https://github.com/loewenthal-corp/shpiel/commit/24f1474d1875e2af1482710c1445e41052b9a850))
* **fsbackend:** prevent snapshot links from truncating blobs ([#292](https://github.com/loewenthal-corp/shpiel/issues/292)) ([6cb964e](https://github.com/loewenthal-corp/shpiel/commit/6cb964e73bf13d75998a555a48ee6fe087bf4a73))
* **release:** write cosign Sigstore bundles ([#293](https://github.com/loewenthal-corp/shpiel/issues/293)) ([28de51d](https://github.com/loewenthal-corp/shpiel/commit/28de51dd5d540c9378d5077cd82bfcc168e775ab))

## [0.3.3](https://github.com/loewenthal-corp/shpiel/compare/v0.3.2...v0.3.3) (2026-12-17)


### Bug Fixes

* **chart:** default the image tag to the release being installed ([#290](https://github.com/loewenthal-corp/shpiel/issues/290)) ([0102999](https://github.com/loewenthal-corp/shpiel/commit/01029991ba8e2b57a621427c79089ab40852562f))
* **deps:** update module github.com/alecthomas/kong to v1.16.1 ([#122](https://github.com/loewenthal-corp/shpiel/issues/122)) ([cff3e62](https://github.com/loewenthal-corp/shpiel/commit/cff3e62ecf27bf5b36f38ec6ef43b498458051c1))
* **deps:** update module github.com/alecthomas/kong to v1.17.0 ([#188](https://github.com/loewenthal-corp/shpiel/issues/188)) ([2c06ca6](https://github.com/loewenthal-corp/shpiel/commit/2c06ca6155d1cef7e7472d5a0da69c700061f01b))
* **deps:** update module github.com/bmatcuk/doublestar/v4 to v4.10.3 ([#123](https://github.com/loewenthal-corp/shpiel/issues/123)) ([0de8e0f](https://github.com/loewenthal-corp/shpiel/commit/0de8e0f65e48c7c798c20fd5fb51f8940501d64c))
* **deps:** update module github.com/bmatcuk/doublestar/v4 to v4.10.4 ([#172](https://github.com/loewenthal-corp/shpiel/issues/172)) ([facaabe](https://github.com/loewenthal-corp/shpiel/commit/facaabe512a9c669f3ead1beaaaf95e008ad3300))
* **deps:** update module github.com/bmatcuk/doublestar/v4 to v4.10.7 ([#236](https://github.com/loewenthal-corp/shpiel/issues/236)) ([984c10e](https://github.com/loewenthal-corp/shpiel/commit/984c10ec94185702b5e3ee341749487392b0e7c9))
* **deps:** update module github.com/google/go-containerregistry to v0.22.1 ([#141](https://github.com/loewenthal-corp/shpiel/issues/141)) ([a4a36d2](https://github.com/loewenthal-corp/shpiel/commit/a4a36d2bac9b1e76f7735cec3ac2c84c1eb968cc))
* **deps:** update module github.com/pierrec/lz4/v4 to v4.1.33 ([#124](https://github.com/loewenthal-corp/shpiel/issues/124)) ([c842645](https://github.com/loewenthal-corp/shpiel/commit/c842645e527760b638a87ff0b65cadd2215045f9))
* **deps:** update module github.com/pierrec/lz4/v4 to v4.1.34 ([#233](https://github.com/loewenthal-corp/shpiel/issues/233)) ([59a0ef3](https://github.com/loewenthal-corp/shpiel/commit/59a0ef3567251c4c8242de6199db6d58b56dfc0a))
* **deps:** update module github.com/pierrec/lz4/v4 to v4.1.35 ([#255](https://github.com/loewenthal-corp/shpiel/issues/255)) ([be0dc66](https://github.com/loewenthal-corp/shpiel/commit/be0dc66e0b8bb685eaf5b25eac9e85995a22c4de))
* **deps:** update module github.com/prometheus/client_golang to v1.25.0 ([#142](https://github.com/loewenthal-corp/shpiel/issues/142)) ([f91071d](https://github.com/loewenthal-corp/shpiel/commit/f91071db1ad1c5586969c1baf2e46608a6cf21b5))
* **deps:** update module golang.org/x/sync to v0.24.0 ([#143](https://github.com/loewenthal-corp/shpiel/issues/143)) ([e57a6da](https://github.com/loewenthal-corp/shpiel/commit/e57a6da3b0119ac89e24b14c1ed244aec1851100))
* **deps:** update module golang.org/x/sync to v0.25.0 ([#208](https://github.com/loewenthal-corp/shpiel/issues/208)) ([300456d](https://github.com/loewenthal-corp/shpiel/commit/300456ddf69df4f5b9deae570cbf0695964ad9bb))

## [0.3.2](https://github.com/loewenthal-corp/shpiel/compare/v0.3.1...v0.3.2) (2026-10-15)


### Bug Fixes

* **backend:** reject non-SHA commit SHAs in fsbackend and s3backend PutManifest ([#110](https://github.com/loewenthal-corp/shpiel/issues/110)) ([8599716](https://github.com/loewenthal-corp/shpiel/commit/85997167e63ddbfd178fea05a7d29ac66c9d6711))

## [0.3.1](https://github.com/loewenthal-corp/shpiel/compare/v0.3.0...v0.3.1) (2026-08-06)


### Bug Fixes

* ci failing on loewenthal-corp/shpiel@main ([#106](https://github.com/loewenthal-corp/shpiel/issues/106)) ([4fe5005](https://github.com/loewenthal-corp/shpiel/commit/4fe50055c0202fd7f83b1075bcc5d8a75586ad02))
* **deps:** update module github.com/google/go-containerregistry to v0.21.8 ([#86](https://github.com/loewenthal-corp/shpiel/issues/86)) ([ea72962](https://github.com/loewenthal-corp/shpiel/commit/ea72962da0557e18c6f700318ae2f13b22e19fd6))
* **deps:** update module github.com/google/go-containerregistry to v0.21.9 ([#100](https://github.com/loewenthal-corp/shpiel/issues/100)) ([f33ea66](https://github.com/loewenthal-corp/shpiel/commit/f33ea6662b3f0746ba7f6fedf5c37beec4467903))
* **deps:** update module github.com/pierrec/lz4/v4 to v4.1.28 ([#95](https://github.com/loewenthal-corp/shpiel/issues/95)) ([092a291](https://github.com/loewenthal-corp/shpiel/commit/092a29108efb65ef0e970c2581ea4602e36ac9fe))
* **deps:** update module github.com/prometheus/client_golang to v1.24.0 ([#64](https://github.com/loewenthal-corp/shpiel/issues/64)) ([6151f68](https://github.com/loewenthal-corp/shpiel/commit/6151f684d53c39db84ccd57187921d11777c50e0))
* **deps:** update module github.com/prometheus/client_golang to v1.24.1 ([#70](https://github.com/loewenthal-corp/shpiel/issues/70)) ([b2353af](https://github.com/loewenthal-corp/shpiel/commit/b2353af62f709b6b0ad01a11c5109763bfcc8286))

## [0.3.0](https://github.com/loewenthal-corp/shpiel/compare/v0.2.0...v0.3.0) (2026-07-16)


### Features

* **s3:** ambient AWS credentials — IRSA web identity, no static keys ([#35](https://github.com/loewenthal-corp/shpiel/issues/35)) ([5b7224a](https://github.com/loewenthal-corp/shpiel/commit/5b7224a362f119765e59c26ff22dfcc6d98606e4))
* **xet:** global chunk-deduplication query + dedup metrics ([#38](https://github.com/loewenthal-corp/shpiel/issues/38)) ([2b0cadb](https://github.com/loewenthal-corp/shpiel/commit/2b0cadbdc3121626e47dd0b3c55d81dd2d34ee9e))
* **xet:** xorb store on s3 — the bucket doubles as the CAS store ([#34](https://github.com/loewenthal-corp/shpiel/issues/34)) ([d906dba](https://github.com/loewenthal-corp/shpiel/commit/d906dba3a9d065a66026c240c88931b2766df934))


### Bug Fixes

* **deps:** update module github.com/alecthomas/kong to v1.16.0 ([#49](https://github.com/loewenthal-corp/shpiel/issues/49)) ([527b0d0](https://github.com/loewenthal-corp/shpiel/commit/527b0d03d4eafb71a37f8b26bc3a5016546c72be))
* **deps:** update module golang.org/x/sync to v0.22.0 ([#39](https://github.com/loewenthal-corp/shpiel/issues/39)) ([ac4ee18](https://github.com/loewenthal-corp/shpiel/commit/ac4ee182a6116fbe2e941297ee6d7eb7152dd411))
* **renovate:** stop pinDigests from mangling the chart's own image tag ([#36](https://github.com/loewenthal-corp/shpiel/issues/36)) ([1123acd](https://github.com/loewenthal-corp/shpiel/commit/1123acd69f8021cce6cfc87b0095089dab6b0e01))

## [0.2.0](https://github.com/loewenthal-corp/shpiel/compare/v0.1.1...v0.2.0) (2026-07-07)


### Features

* **backend:** s3-compatible bucket backend (type: s3) ([#33](https://github.com/loewenthal-corp/shpiel/issues/33)) ([e972240](https://github.com/loewenthal-corp/shpiel/commit/e9722406be4b2297d1da55cc137ab0bf4342a661))


### Bug Fixes

* **website:** make website CI pass under the pnpm 10→11 upgrade ([#26](https://github.com/loewenthal-corp/shpiel/issues/26)) ([5d727ee](https://github.com/loewenthal-corp/shpiel/commit/5d727ee748eb80e876ac399ba88159cc2446eb0d))

## [0.1.1](https://github.com/loewenthal-corp/shpiel/compare/v0.1.0...v0.1.1) (2026-07-03)


### Bug Fixes

* give HTTP clients private transports ([0d381ca](https://github.com/loewenthal-corp/shpiel/commit/0d381ca35aa29496a2ea8f29260edb8b0cc1b185))
* zot-compatible chunked blob commits, /api/validate-yaml, xet error mapping ([#21](https://github.com/loewenthal-corp/shpiel/issues/21)) ([8171ff1](https://github.com/loewenthal-corp/shpiel/commit/8171ff14e013ceac581c18a58664a1e069a99d4c))

## [0.1.0](https://github.com/loewenthal-corp/shpiel/compare/v0.0.1...v0.1.0) (2026-07-02)


### Features

* M0 read path — HF-compatible relay with pull-through caching ([eaa9d9f](https://github.com/loewenthal-corp/shpiel/commit/eaa9d9f4f6501d1a4355bf8449c8949d10a463d0))
* M1 write path + OCI backend — push_to_hub lands artifacts in Zot ([cf352a3](https://github.com/loewenthal-corp/shpiel/commit/cf352a3861e7485b477e2ff954487187724a9ddb))
* M2 ops-ready — replication, audit, admin API, Helm chart, Spegel docs ([5180544](https://github.com/loewenthal-corp/shpiel/commit/51805440cbcce95f5f502f76b4bad5313621caaf))
* Xet protocol server — unmodified hub 1.x uploads and chunk-level reads ([7d49856](https://github.com/loewenthal-corp/shpiel/commit/7d49856bf3755115f366e4c5391357ba18a4f80c))


### Bug Fixes

* stop yamlfmt fighting release-please over Chart.yaml ([d3869ea](https://github.com/loewenthal-corp/shpiel/commit/d3869eaac76632c80b427dc4f608e332e7a6b6fa))
