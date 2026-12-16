# Changelog

## [0.10.0](https://github.com/abn/dbos-relay/compare/v0.9.0...v0.10.0) (2026-12-16)


### Features

* **api:** add workflow extension writes ([00d8ed3](https://github.com/abn/dbos-relay/commit/00d8ed38cadb23df0fe3aa2ec9636075f8f549af))
* **api:** allow partitioned queues in autoscaling policies ([62bc363](https://github.com/abn/dbos-relay/commit/62bc3635eb5675a61db98f941cecc483b4524d76))
* **api:** enforce auth method allowlist ([d721df3](https://github.com/abn/dbos-relay/commit/d721df3151d9cda5178af00f940553ee0b177fb2))
* **api:** expose schema-142 client fields ([ccc77ed](https://github.com/abn/dbos-relay/commit/ccc77eda1180b4a55d5365fcb92a0be85f99e7d4))
* **config:** add auth method allowlist ([a92c46e](https://github.com/abn/dbos-relay/commit/a92c46e2024409e363010d9115e7b78611724fc7))
* **dataplane:** move Direct engine to Go SDK v1.11 ([6d40f6d](https://github.com/abn/dbos-relay/commit/6d40f6d9f78866017c7897710f7a079cc8590a8a))


### Bug Fixes

* **api:** raise application name limit to 256 characters ([d15d83a](https://github.com/abn/dbos-relay/commit/d15d83ac56d70562a495f04fb59aeb0b204a8085))
* **autoscale:** count only runnable backlog ([67a7249](https://github.com/abn/dbos-relay/commit/67a7249260dc240006105573e8e9f68b3572bc19))
* **dataplane:** cancel delayed and suspended workflows in retention timeout sweep ([b0915e5](https://github.com/abn/dbos-relay/commit/b0915e537f3aff3914577b864d9f84d410b1c67d))
* **dataplane:** fail closed on sharded rows ([6384ad1](https://github.com/abn/dbos-relay/commit/6384ad1cc98503ce82f6c6da05a74afd7bad49bb))
* **dataplane:** harden schema guard against logger filtering and gaps ([cb1cf51](https://github.com/abn/dbos-relay/commit/cb1cf51704301822034b39942ced2016e4b0800e))
* **site:** clarify wiki log and order pages ([1543275](https://github.com/abn/dbos-relay/commit/1543275651002a234911f7f07ccd5cd8ae2c81cd))
* **store:** keep rollback clean when app names exceed 255 ([442db06](https://github.com/abn/dbos-relay/commit/442db065c219d37126e5f3129898ded0995ea381))

## [0.9.0](https://github.com/abn/dbos-relay/compare/v0.8.0...v0.9.0) (2026-12-15)


### Features

* **api:** report trusted proxy auth in status ([d8b0103](https://github.com/abn/dbos-relay/commit/d8b01035120d13b8470051af3511d16316c5a8c6))
* **config:** add proxy logout URL setting ([7826702](https://github.com/abn/dbos-relay/commit/782670289c45e5568dd5b933ea8e63ffee34e2d2))
* **console:** use gateway logout for proxy sessions ([c15b135](https://github.com/abn/dbos-relay/commit/c15b135267b69ccd855ced4dab41cd7fc37099ce))
* log auth method and subject per request ([059f1f4](https://github.com/abn/dbos-relay/commit/059f1f43e0ef1698419db2e4a859b6aa8a4e00da))


### Bug Fixes

* **api:** share trusted proxy request check ([ab9f8c4](https://github.com/abn/dbos-relay/commit/ab9f8c4021d35f9dcd0de50772353841aa99e595))
* **console:** harden proxy sign-out ([e3fb90d](https://github.com/abn/dbos-relay/commit/e3fb90dd4cfa957e23625c0ca5575ffd51c5e755))
* fail startup on declarative config errors ([312ea92](https://github.com/abn/dbos-relay/commit/312ea921f24fe5e5a6cbad15a4d002c7abb9946c))
* **site:** render nested log pages ([fe3b01d](https://github.com/abn/dbos-relay/commit/fe3b01d590991801de5294a31afef7a0391cd9de))
* warn when proxy auth lacks a secret ([7e09ac9](https://github.com/abn/dbos-relay/commit/7e09ac9e41de8e03386dd8be0330b238c7e476de))

## [0.8.0](https://github.com/abn/dbos-relay/compare/v0.7.0...v0.8.0) (2026-12-15)


### Features

* **auth:** add browser OIDC login ([9d50c33](https://github.com/abn/dbos-relay/commit/9d50c335fd7b02e17bfb1c5d02fb91ce5bc8a380))
* **auth:** add trusted gateway identity headers ([f0b393d](https://github.com/abn/dbos-relay/commit/f0b393df0964f76519b458fcd8653918d136c6ce))
* **auth:** support EC and RSA-PSS OIDC JWTs ([6541b44](https://github.com/abn/dbos-relay/commit/6541b44a5a90746e4ce60c793c661fc730766266))
* **console:** label opaque payloads ([8b25c5a](https://github.com/abn/dbos-relay/commit/8b25c5a1855c0bc4c74e2a1b570f0b86e8c5522c))
* **identity:** add domain and member provisioning ([29c095b](https://github.com/abn/dbos-relay/commit/29c095bee17c875dc7a38ed00cdff7d411e4e0ef))


### Bug Fixes

* **api:** omit revoked keys from token list ([6ed031a](https://github.com/abn/dbos-relay/commit/6ed031abe7f9d50bef2ba1fe7bb765110787b345))
* **console:** mint keys with default permissions ([35d7218](https://github.com/abn/dbos-relay/commit/35d7218e7b02afbe97b32b5754f919b6bf1d98ae))
* **identity:** reconcile domain claim enrollment ([a8ca43d](https://github.com/abn/dbos-relay/commit/a8ca43d5750ed6f69b6b8d5c1591f2b3bf1dcc1c))

## [0.7.0](https://github.com/abn/dbos-relay/compare/v0.6.0...v0.7.0) (2026-11-06)


### Features

* **brand:** replace the circuit mark with two nodes ([636cad7](https://github.com/abn/dbos-relay/commit/636cad73f257bad88c58f594375e21299b306176))
* **cli:** add relay doctor preflight ([#99](https://github.com/abn/dbos-relay/issues/99)) ([597b898](https://github.com/abn/dbos-relay/commit/597b8987ee717e7623d65f22bf9fb44a1cf3adee))
* **console:** inspect events and send workflow messages ([#101](https://github.com/abn/dbos-relay/issues/101)) ([3ca8fbf](https://github.com/abn/dbos-relay/commit/3ca8fbf11ba0617676bf3a10ff027b96b4c422dd))
* **console:** overhaul the application interface ([453d065](https://github.com/abn/dbos-relay/commit/453d065936db51396212123624989aafdd05d699))
* **dataplane:** add Direct mode write operations ([#98](https://github.com/abn/dbos-relay/issues/98)) ([6c66b5e](https://github.com/abn/dbos-relay/commit/6c66b5ec837cd7650cce919a322e6ada6e9bb2af))
* **dataplane:** serve Direct metrics and retention ([#100](https://github.com/abn/dbos-relay/issues/100)) ([f7d0753](https://github.com/abn/dbos-relay/commit/f7d07534d35520e3e0d2c196b10d0f94036d02e1))
* **direct:** add database recovery and probe ([a523b2a](https://github.com/abn/dbos-relay/commit/a523b2ae2104f64c25a057b56638dbb20a6628cb))
* **direct:** add direct mode engine and routing ([10844a0](https://github.com/abn/dbos-relay/commit/10844a0a8216b9b8e98e14fd0ddc5f604f7f0045))
* **site:** add dark mode to the landing page ([30152d2](https://github.com/abn/dbos-relay/commit/30152d2c5a730208c262a06777a7eb8e03f413ee))
* **site:** redesign landing page ([46f9a46](https://github.com/abn/dbos-relay/commit/46f9a4676c3a33925375638483c38b741b4f0a64))

## [0.6.0](https://github.com/abn/dbos-relay/compare/v0.5.0...v0.6.0) (2026-10-11)


### Features

* **protocol:** forward is_fork workflow filter ([8162426](https://github.com/abn/dbos-relay/commit/8162426584adfe7d2833f9d52185d8fc3880abdf))


### Bug Fixes

* **dataplane:** record is_fork fallback gap and pin wire shape ([a67d944](https://github.com/abn/dbos-relay/commit/a67d944ce4759db7ce22b70808ebfa6ce02b55a0))

## [0.5.0](https://github.com/abn/dbos-relay/compare/v0.4.0...v0.5.0) (2026-10-01)


### Features

* **api:** allow renaming an api key ([b7fdeb5](https://github.com/abn/dbos-relay/commit/b7fdeb59d0ea3f09c98f8e9ababbd8ac424b2fe8))
* **api:** support workflow rewind ([d7d655a](https://github.com/abn/dbos-relay/commit/d7d655a0f663091fbbe7d2a742ebb1172620a126))
* **protocol:** carry queue partition limits ([25cbfa9](https://github.com/abn/dbos-relay/commit/25cbfa90930aa92d153b00cddeea70b13119e010))


### Bug Fixes

* **compose-sdk:** add healthchecks to sample apps ([34f2333](https://github.com/abn/dbos-relay/commit/34f233304ab0ee535a987950a0a7dd30d0a70ceb))
* **examples:** back off step-record DB retries ([#47](https://github.com/abn/dbos-relay/issues/47)) ([76cb6ae](https://github.com/abn/dbos-relay/commit/76cb6aec19fc0b615981842f4e52734e6fd95457))
* **examples:** fail loud on go http bind failure ([895d883](https://github.com/abn/dbos-relay/commit/895d8830d8c968d0e05e2a3b9f3051293f814ca1))
* **examples:** set config for both roles ([#59](https://github.com/abn/dbos-relay/issues/59)) ([21775a3](https://github.com/abn/dbos-relay/commit/21775a3e944050695f1eb8c5d5203074939ff9ae))
* **liveness:** sweep stranded dead executors ([1311300](https://github.com/abn/dbos-relay/commit/131130065dfe398406c1b471d6da66e48659e82c))
* **verify:** handle TypeScript out-of-line inputs ([#61](https://github.com/abn/dbos-relay/issues/61)) ([0057098](https://github.com/abn/dbos-relay/commit/0057098435de88bf09523fb9428b995d053dd296))
* **verify:** wait out chaos cell startup races ([#60](https://github.com/abn/dbos-relay/issues/60)) ([1bf099e](https://github.com/abn/dbos-relay/commit/1bf099ebd35aacca7acfc4b35af53c32f6bc593a))

## [0.4.0](https://github.com/abn/dbos-relay/compare/v0.3.0...v0.4.0) (2026-09-22)


### Features

* **api:** add organization directory endpoint ([1f73e31](https://github.com/abn/dbos-relay/commit/1f73e3182103f819fb422120236f22748635cf76))
* **dashboard:** add organization selector ([1be5f08](https://github.com/abn/dbos-relay/commit/1be5f086beda793607dd538c5deab6f7ab83f698))


### Bug Fixes

* **dashboard:** require positive executor timeout ([43281e0](https://github.com/abn/dbos-relay/commit/43281e047ca64607a0923a855da49fe85f54245c))
* **verify:** serialize Python sample migrations ([91040d4](https://github.com/abn/dbos-relay/commit/91040d4cc0bddf5024adc365a93e6384dcbb6075))

## [0.3.0](https://github.com/abn/dbos-relay/compare/v0.2.1...v0.3.0) (2026-09-21)


### Features

* **audit:** Conductor audit log parity ([b6485e0](https://github.com/abn/dbos-relay/commit/b6485e050be15f68d16f8f047298dc2f41c35557))
* **auth:** full Conductor permission catalog ([66f3db1](https://github.com/abn/dbos-relay/commit/66f3db1cd1d38757b7e5b18d000f19cbfd22a6c1))
* **autoscale:** Conductor autoscaling parity ([aa53b6b](https://github.com/abn/dbos-relay/commit/aa53b6bd12bf2bd397a4cd06a8457127a7f21b57))
* **dashboard:** add metrics explorer view ([42d3390](https://github.com/abn/dbos-relay/commit/42d33902d1fba348279f06ca06aead0d9ed71eb5))
* **dashboard:** add roles management view ([0d8f6d2](https://github.com/abn/dbos-relay/commit/0d8f6d2495a197aed95dde4f273224389d0811f0))
* **dashboard:** settings, autoscaling, and audit views ([be9002a](https://github.com/abn/dbos-relay/commit/be9002a351e17f9bd6a40116608c60f07f5aebab))
* **dev:** real dbosctl device login parity ([352e223](https://github.com/abn/dbos-relay/commit/352e22387c587f421387b0a482fb457cbc0a3057))
* **metrics:** workflow and step metrics parity ([738cd49](https://github.com/abn/dbos-relay/commit/738cd49d9d61137ffc953473f08b808beaed3bd1))
* **retention:** resume guard and search proof ([021a54f](https://github.com/abn/dbos-relay/commit/021a54fe7648fb65555766d8a7d99b0f2639d08f))
* **site:** add client-side search to documentation wiki ([99060f1](https://github.com/abn/dbos-relay/commit/99060f146edf274db9d6b297b90678ca1b437f30))
* **site:** automate landing page titlebar sync at build time ([c339d75](https://github.com/abn/dbos-relay/commit/c339d754a35a18a1f7222fa34905d993607610be))


### Bug Fixes

* **api:** validate UpdateApp values ([895d1e5](https://github.com/abn/dbos-relay/commit/895d1e5c123800f2d559e59753146bdce68e049b))
* **cli:** retry database open on startup ([a5043e8](https://github.com/abn/dbos-relay/commit/a5043e81653df4c6586a9f9b0718a6e1149ae662))
* **dashboard:** fingerprint asset filenames ([18bbbc4](https://github.com/abn/dbos-relay/commit/18bbbc45e8d1e1b72e66a7a71891a0abcb053a58))
* **dataplane-test:** wait for live workflow result ([6f2266a](https://github.com/abn/dbos-relay/commit/6f2266aaab7833c6c40fc73f69a9a66b5ab2d83c))
* **hub:** decouple lease touch from ping loop ([9324375](https://github.com/abn/dbos-relay/commit/93243754602bc6134f958b21db78bbff5d670125))
* **playground:** mock new dashboard views in bridge ([bb93eb3](https://github.com/abn/dbos-relay/commit/bb93eb36597dc7678d7617e79a3b0ce9b55b13de))
* **site:** align repo URL, changelog nav order, and cta style ([69b9b46](https://github.com/abn/dbos-relay/commit/69b9b463598f06897dfe976e281c43fcd5bef1bb))
* **site:** align titlebar version with latest release ([005b740](https://github.com/abn/dbos-relay/commit/005b7405936e6f38eda660851169ef1bb80881cd))
* **verify:** bound DEAD detection inside the chaos deadline ([03c6871](https://github.com/abn/dbos-relay/commit/03c6871b1e929675c474ad410702850b9d5fc4d7))
* **verify:** close leaked SDK client pools ([b4b9757](https://github.com/abn/dbos-relay/commit/b4b97573e7cdaa156a07edf62955c3dee68d5c1f))
* **verify:** correct heartbeat docs ([765f2ca](https://github.com/abn/dbos-relay/commit/765f2ca17ad25196d404b8cad0b2e3ec799c2f4e))
* **verify:** cover lazy init warning ([198cf7b](https://github.com/abn/dbos-relay/commit/198cf7bd92b7e8a1e325b05da22e834919ce38eb))
* **verify:** diagnose data-plane flakes ([ed9a10a](https://github.com/abn/dbos-relay/commit/ed9a10a98051b80639ceccbf8ec6e63d4477e01d))
* **verify:** retry offline cancel and resume ([48317e3](https://github.com/abn/dbos-relay/commit/48317e3c70f8c04108891fb6d7dada2e4d9ffb04))
* **verify:** serialize TypeScript sample migrations ([05d6a6c](https://github.com/abn/dbos-relay/commit/05d6a6c4be17670ab3a2c243baf7dd9a0e9a2ccd))
* **verify:** shared mutation retry helper ([a741180](https://github.com/abn/dbos-relay/commit/a741180fcaa17d338203b31716cb474c5dbc97e1))
* **verify:** stabilize Python sample startup ([f777af2](https://github.com/abn/dbos-relay/commit/f777af2b50f3ddb4612dfd379e9c334b98c1a275))

## [0.2.1](https://github.com/abn/dbos-relay/compare/v0.2.0...v0.2.1) (2026-09-18)


### Bug Fixes

* **console:** resolve dag collision and duration tracking ([7d28fb6](https://github.com/abn/dbos-relay/commit/7d28fb68e58bc29fd1de5315f6b8fc3c6d444870))
* **playground:** align bridge executor model and api tokens ([b495895](https://github.com/abn/dbos-relay/commit/b495895adbb8c01bab7f7e023287e046630f3b7e))
* **test:** minimize connection pools for multi-sdk tests ([6dc7121](https://github.com/abn/dbos-relay/commit/6dc7121661e6208fe07c57b4e30ed31b8af02ccb))

## [0.2.0](https://github.com/abn/dbos-relay/compare/relay-v0.1.0...relay-v0.2.0) (2026-09-18)


### Features

* add safety guards and state cleanup to CLI conformance runner ([5d7ca7f](https://github.com/abn/dbos-relay/commit/5d7ca7fbc40347841cb574943d0211b08cb4e7f5))
* add the go module, quality gate, and CI ([65b783d](https://github.com/abn/dbos-relay/commit/65b783dbac431d43c4242077a6c02e67116f7eb0))
* **agents:** add conformance auditor agent, rules, and progressive skill ([25de3bc](https://github.com/abn/dbos-relay/commit/25de3bc604fd8fd4f1b2276d11843883810bb6d2))
* **alerting,docs:** evaluate tenant alerts concurrently and clarify connection guardrails ([0e7991d](https://github.com/abn/dbos-relay/commit/0e7991dacdc0cfc8f11e3b42db046537777ff7bd))
* **alerting:** add channel dispatchers and v2 alert rules ([60b90de](https://github.com/abn/dbos-relay/commit/60b90deffa1ef8fcfd1e142ae51818aa644dacf5))
* **alerting:** add external webhook dispatchers and secret redaction ([343696b](https://github.com/abn/dbos-relay/commit/343696bdc1a812f270c359018820f26bb18a0599))
* **alerting:** implement alerting rules management, evaluation, and WebSocket alert dispatch ([3ad1168](https://github.com/abn/dbos-relay/commit/3ad11689579d2b2b33e0b0b1f92809dcb099d7c7))
* **alerting:** implement robust alert evaluation and metrics scrape parity ([9e0d223](https://github.com/abn/dbos-relay/commit/9e0d22323c0625866e6101371b6c4fc5e993bfb1))
* **api,router:** enforce problem details, typed error mapping, and lifecycle dispatch ([95061f9](https://github.com/abn/dbos-relay/commit/95061f9e5472b67e401f391fd01328ee9515b07e))
* **api:** add executor listing endpoint and mount websocket hub in serve ([9ae5740](https://github.com/abn/dbos-relay/commit/9ae5740cc46700341cbb796bac20d0efb76b33de))
* **api:** add needs-attention board and recovery flap detection ([a3ea843](https://github.com/abn/dbos-relay/commit/a3ea84354b551635de530a0ad44cc4c8bf9ede82))
* **api:** add Server-Sent Events streaming mode for real-time telemetry ([03d2229](https://github.com/abn/dbos-relay/commit/03d2229f58c4605e3e490d550add28cb70bcb7aa))
* **api:** complete application lifecycle, version dispatch, autoscale stubs, and audit parity ([5a426b1](https://github.com/abn/dbos-relay/commit/5a426b1d9104a6183da1dc43e49cbc1fecb367fc))
* **api:** configure oapi-codegen and generate REST server types ([2b11107](https://github.com/abn/dbos-relay/commit/2b11107476a5f5926fe5dc8af810b7b61b008a8e))
* **api:** define Server struct and RFC 9457 error helpers ([bb635a3](https://github.com/abn/dbos-relay/commit/bb635a3bfb9382542ed76ac82a93c88a46c86286))
* **api:** implement queue, schedule, and metrics endpoints ([ca17f10](https://github.com/abn/dbos-relay/commit/ca17f1099825e6ffc567710a012b0779735e5b4c))
* **api:** implement workflow mutations, app management, tokens, and OIDC stubs ([d1e5e02](https://github.com/abn/dbos-relay/commit/d1e5e02559e4e4e1e741da07f31eae5f52e7ca52))
* **api:** implement workflow read and inspection endpoints ([c5621bd](https://github.com/abn/dbos-relay/commit/c5621bd592755a14f2bb9a7d1e9fc076cb697d6d))
* **api:** mount strict-server routes and wire router into serve ([3273666](https://github.com/abn/dbos-relay/commit/32736668a634fb3f2322e1ef8ed9364aa8cff1ef))
* **api:** serve health and the vendored specification ([b814a46](https://github.com/abn/dbos-relay/commit/b814a46aa7d96f4b01e7725e4e52b8ebebe5e693))
* **auth:** export apikey hash function and support declarative conductor keys ([296ffdf](https://github.com/abn/dbos-relay/commit/296ffdf1a582d5bddc2bbba1764dfdf17ede9641))
* **auth:** mint and verify scoped API keys ([40aa5e5](https://github.com/abn/dbos-relay/commit/40aa5e51a9f87870e745e4eef9f6aad55cae6c0a))
* **auth:** unify authorization middleware and enforce scoping ([74a0595](https://github.com/abn/dbos-relay/commit/74a0595318648a3555188fffea4da080134845da))
* **brand:** introduce circuit handoff brandmark and favicon ([65981de](https://github.com/abn/dbos-relay/commit/65981de73a830be7bc633a02fe7862ab43a3fc86))
* **cli:** add serve, migrate, apikey, and openapi commands ([bc35205](https://github.com/abn/dbos-relay/commit/bc352053bbf7a5d879f96296f900bee4892c4aeb))
* **cli:** refuse to write secrets to unignored repository paths ([b290e40](https://github.com/abn/dbos-relay/commit/b290e4003e4257f31c3413735770ceadf6c480a4))
* **config:** load and validate server configuration ([3412460](https://github.com/abn/dbos-relay/commit/3412460b02d9fe3416e9058d9f587f5a34f37011))
* **conformance:** add automated test suite and CLI runner ([2973482](https://github.com/abn/dbos-relay/commit/29734826036b58a88cf22056d2b3509d6b086827))
* **console:** add foldable sidebar navigation and fix playground header status pill ([f87e0e4](https://github.com/abn/dbos-relay/commit/f87e0e447479d8fdf7a89580fd8008856bcd1017))
* **console:** enhance workflow DAG canvas, inspection, and fleet telemetry ([e3f98d9](https://github.com/abn/dbos-relay/commit/e3f98d9a42bf6df3c824152d7149232ee49d1a8e))
* **dashboard:** implement embedded web dashboard with SVG step DAG and fleet controls ([97b12ca](https://github.com/abn/dbos-relay/commit/97b12caefc863289e19fdea4e16575ae2727a580))
* **dashboard:** implement workflow fork and correct Restart behaviour ([534b559](https://github.com/abn/dbos-relay/commit/534b5592f308fc0f0e00f4fadae90bbff8395c88))
* **dashboard:** improve application data access visibility, fix api keys glyph, and document multi-database architecture ([24146f2](https://github.com/abn/dbos-relay/commit/24146f2f8c1dcc095d34813709d3afeb459f33ab))
* **dashboard:** show data access mode and data plane context in application details ([d16718c](https://github.com/abn/dbos-relay/commit/d16718c3fdee0daa209985125363e98c6abaf898))
* **dashboard:** show fleet overview across all applications with per-section filtering ([7a47926](https://github.com/abn/dbos-relay/commit/7a47926edafba25e7d497a5a44fbfbe82b410c7f))
* **dashboard:** surface OIDC login flow on unauthenticated requests ([52f2360](https://github.com/abn/dbos-relay/commit/52f2360d7af297393885d78f26ef7378c3b847c2))
* **dataplane:** add optional SDK client data plane integration ([5cac2e3](https://github.com/abn/dbos-relay/commit/5cac2e38b5747bda4df7120154467ddbd407aea4))
* **declarative:** add manifest schema, diff/apply engine and CLI commands ([882c86a](https://github.com/abn/dbos-relay/commit/882c86abc1553da6112a156f3ee9c1dafc5eb046))
* **deploy,ha:** dual-instance scale compose cluster and scale test suite ([044baa6](https://github.com/abn/dbos-relay/commit/044baa629b64c12d8211e31bab0edd0190c5cd65))
* **examples:** convert python sample to uv script dependencies ([880cc98](https://github.com/abn/dbos-relay/commit/880cc98083cccb04e71f2f46be871cb7159b8740))
* **fakeexecutor:** add scriptable test double with fault injection ([02491e4](https://github.com/abn/dbos-relay/commit/02491e4e2ffc4449f03b6e853da19e36f8130384))
* **ha:** implement instance registration, heartbeats, and lease adoption manager ([f1cf211](https://github.com/abn/dbos-relay/commit/f1cf211ee047e220e775a7a54ab68532215d97b2))
* **ha:** implement startup lease reconciliation, orphan adoption, and lease heartbeats ([680811b](https://github.com/abn/dbos-relay/commit/680811b4888d7e0922d97b852fc0188032806c72))
* **hub:** implement connection handling, registry, and request multiplexing ([bd089e5](https://github.com/abn/dbos-relay/commit/bd089e5903deff3c9ef07108d916ac63177c6306))
* **identity:** implement OIDC token validation, access control, and domain claims ([25c8833](https://github.com/abn/dbos-relay/commit/25c88333632c6f1ef882dd8ea68b1bdb47af03e7))
* **liveness,ha:** atomic dead transitions, retry budgets, and lease fencing ([bef10c6](https://github.com/abn/dbos-relay/commit/bef10c6d620063238b6c7ec94b1d28560f872863))
* **liveness,ha:** implement lease reconciliation, dead executor eviction, and ha failover ([ef452c4](https://github.com/abn/dbos-relay/commit/ef452c4848f70163bb863a74f2c49a6b5d0cb6f4))
* **liveness:** implement lifecycle state machine, timers, recovery dispatch, and hub integration ([f32144c](https://github.com/abn/dbos-relay/commit/f32144c638a3ee993dd2169df89065a93811a141))
* **liveness:** record recovery dispatches and verify cross-version recoveries ([627253b](https://github.com/abn/dbos-relay/commit/627253bb0a1a0901f21ecd31f120ac5acb7fd581))
* **metrics:** add OpenMetrics scrape endpoint and wire to server ([3a0d266](https://github.com/abn/dbos-relay/commit/3a0d266716cf3dd751c57197b8ac637b5e01782d))
* **observability:** add Grafana dashboard, Prometheus alerts and verify-live ([574e94e](https://github.com/abn/dbos-relay/commit/574e94efa248f6065a275222fa1c064705428636))
* **ops,store:** harden operational hygiene, migrations, and release pipeline ([4fc3d3c](https://github.com/abn/dbos-relay/commit/4fc3d3c9f2c55072a3d47d17e2bca51f88c87eea))
* **problem:** add RFC 9457 problem responses ([773a6a8](https://github.com/abn/dbos-relay/commit/773a6a867a204312a7265174be84239b1e01cbf7))
* **protocol:** implement protocol types, envelope, and codec with golden tests ([9f769ae](https://github.com/abn/dbos-relay/commit/9f769aec24f977eb136575aca9a6c8f362ffbff3))
* **router:** fallback to data-plane on absent executor and add served-from tracking ([97cfc87](https://github.com/abn/dbos-relay/commit/97cfc873e23655ccaada25363e6c8d93eeab29db))
* **router:** implement signed peer forwarding, loop prevention, and server routing ([4f7b1e3](https://github.com/abn/dbos-relay/commit/4f7b1e326529e622fb91b21f78b97a3a12c269f5))
* **router:** route requests by org and app to live executors ([1428805](https://github.com/abn/dbos-relay/commit/142880504b99c5b4691148272b97a944b533660a))
* **site:** add interactive in-browser playground with PGlite and embedded Relay console ([4148350](https://github.com/abn/dbos-relay/commit/4148350fb54ce555cb6d9bc3d69fb1b05dbd1904))
* **site:** add syntax highlighting, sync theme toggle, and logo hover fold trigger ([be8e04f](https://github.com/abn/dbos-relay/commit/be8e04fd5bc8662da91e1cba7716b99c391aceb3))
* **site:** align title bars, separate breadcrumbs, and optimize screenshots with webp ([41bdd1f](https://github.com/abn/dbos-relay/commit/41bdd1f214cc05f5fc038c7769cbb873bfb21c14))
* **site:** collapse sidebar sections by default with accordion interaction ([9523321](https://github.com/abn/dbos-relay/commit/9523321522a289211a1afcae69b650ef76fd13b2))
* **site:** collapsible docs sidebar and dynamic mermaid rendering ([6a0980a](https://github.com/abn/dbos-relay/commit/6a0980a594b9eea373639bed24c66beadb7ff32e))
* **site:** create Cloudflare-deployable project landing page and documentation site ([50c703f](https://github.com/abn/dbos-relay/commit/50c703f6d9d414e48b321f39cdf1b5fe6610a83b))
* **site:** separate server quickstart and application config into distinct blocks ([87a41c6](https://github.com/abn/dbos-relay/commit/87a41c6351f850ec806f1a973a4608bda0524e69))
* **store:** add executor dead, deletion, and lease adoption queries ([16ab05e](https://github.com/abn/dbos-relay/commit/16ab05e6b3c09ee7306941498f225260074e11b6))
* **store:** add executor registration, heartbeat, and lifecycle queries ([970d4fa](https://github.com/abn/dbos-relay/commit/970d4fa5a281467252bef955c6fe2fd26ed46c82))
* **store:** add instances and alerting rules migrations, queries, and models ([5b48fa6](https://github.com/abn/dbos-relay/commit/5b48fa632fd017174d35a14842620a019c8ba5d3))
* **store:** add queries for application and organisation management ([23fb91e](https://github.com/abn/dbos-relay/commit/23fb91e5053efc75eeb090aa40f703138ac9ebdd))
* **store:** add the schema, migrations, and query layer ([7bd9894](https://github.com/abn/dbos-relay/commit/7bd9894ed1389a05835ddf5eb757e945663278af))
* **store:** add transaction helper for multi-statement mutations ([8dc96f3](https://github.com/abn/dbos-relay/commit/8dc96f38c06adec318206afe5847766bae413a37))
* **store:** atomic cas queries, retention scheduling, and scan optimizations ([c094573](https://github.com/abn/dbos-relay/commit/c0945732c13c3245ced980c677ae857459637db2))
* **store:** implement dual-engine storage architecture and embedded SQLite mode ([3c94e05](https://github.com/abn/dbos-relay/commit/3c94e052478302e7ffc23e208fe379b91c2e6368))
* **verifysdk:** achieve Java SDK verification parity across matrix cells ([7085a79](https://github.com/abn/dbos-relay/commit/7085a79277c4f5b435503e9e79b8f8231957e3c2))


### Bug Fixes

* **api:** align metrics dispatch request, resolve application uuid, and map values ([bf37e5a](https://github.com/abn/dbos-relay/commit/bf37e5a69946e2eaa0571660f47e2eb64204df98))
* **api:** align workflow aggregate mappers with typed protocol rows ([7b17532](https://github.com/abn/dbos-relay/commit/7b1753244923d3e36d34b8dc35d21d8504b650b4))
* **api:** allow application authenticated access to metrics and harden verification matrix ([66bc2f2](https://github.com/abn/dbos-relay/commit/66bc2f212b416c0743bdd8f145480f726e45e567))
* **api:** clamp queue limits, centralize grace period, and unify time parsing ([1ac93bf](https://github.com/abn/dbos-relay/commit/1ac93bf255b4dd7773dec0b7e4ca024aa823b547))
* **api:** enforce authentication and authorization on user registration ([a65ca90](https://github.com/abn/dbos-relay/commit/a65ca903d3ffa539fa34e2ee617cab652cc5cb44))
* **api:** enforce problem details for parameter errors and validate entity names ([04e9324](https://github.com/abn/dbos-relay/commit/04e932489da53256a407812f8cce75efb9aa2687))
* **api:** propagate executor error messages in queue and schedule handlers ([b8c8c1d](https://github.com/abn/dbos-relay/commit/b8c8c1dea39e3451dc70bdbc41c5865720b8f441))
* **api:** reject stranded forks with 409 and track on attention board ([96eaaf5](https://github.com/abn/dbos-relay/commit/96eaaf5931af3ca5fac5393fdc9ca537c270bf29))
* **api:** restrict token minting permissions and app scopes for non-admin callers ([da29419](https://github.com/abn/dbos-relay/commit/da294190dfc760dab9b24ca4fec01c5a92fd6a2e))
* **api:** secure configuration, errors, and secrets ([59d0899](https://github.com/abn/dbos-relay/commit/59d0899e02171d35f910a3c00af76b75808ee2c6))
* **audit:** implement correct and filtered audit logging ([cb91a45](https://github.com/abn/dbos-relay/commit/cb91a459d90dd4bf70a8c39dcb8a8096a2f505d7))
* **auth:** enforce fine-grained role checks and deny empty api key permissions ([76b2d94](https://github.com/abn/dbos-relay/commit/76b2d94d3eaef36f449689dde14e7dd1242523e8))
* **auth:** strict OIDC and JWKS validation ([9940508](https://github.com/abn/dbos-relay/commit/9940508cf4a91c26d99991864c4a6f8bbb834afe))
* **auth:** unify authorization middleware, tenant scoping, and credentials validation ([d98b127](https://github.com/abn/dbos-relay/commit/d98b127691392a31200faae42887aef0c9c71bcb))
* **ci:** harden sdk recovery and fork polling ([02fc1dd](https://github.com/abn/dbos-relay/commit/02fc1ddd1f8142dd5f4ae9b461db2c9fb9023659))
* **ci:** harden step recording and extend polling ([53366c6](https://github.com/abn/dbos-relay/commit/53366c64e5eb6d29151a33e07ef32e6478eda074))
* **ci:** stabilize sdk stack startup and chaos ([ed02692](https://github.com/abn/dbos-relay/commit/ed02692f5c4a9215a7eeb3dbbb08c73b920b0899))
* **cli:** resolve declarative data plane connection string from environment or file ([dc1d148](https://github.com/abn/dbos-relay/commit/dc1d148604435b28b8ed54e593d07c6b4db3e5dd))
* **console:** prevent title bar text wrapping and resolve workflow breadcrumb rendering ([1b0d701](https://github.com/abn/dbos-relay/commit/1b0d7012f98222811848aa7d5db8bb6724fbdb28))
* **core:** improve data plane fallback, hub retry budget, and liveness recovery ([09ba57d](https://github.com/abn/dbos-relay/commit/09ba57d9d0b7af84d3f98f7b787bf220c7238842))
* **core:** resolve critical security, concurrency, and routing regressions ([dceca42](https://github.com/abn/dbos-relay/commit/dceca425928e4f31fbf38aa74cc3f80473d1c365))
* **dashboard:** add prefers-reduced-motion and neutral focus shadow ([d120844](https://github.com/abn/dbos-relay/commit/d12084474f6f0ed9f1c03172321c51a4d5477ae8))
* **dashboard:** align API Key model with OpenAPI specification ([5f4a33c](https://github.com/abn/dbos-relay/commit/5f4a33ca72641e8d5e0572959c80dab8d5c4c7c4))
* **dashboard:** filter dashboard on app selection and deduplicate title bar filter ([3281341](https://github.com/abn/dbos-relay/commit/32813416c5e512448243b7119e385adc73866dfa))
* **dashboard:** prevent HTML injection in inline event handlers ([200f65b](https://github.com/abn/dbos-relay/commit/200f65b0fb4cd47df5823979fb2783bdea72dd5a))
* **dashboard:** replace raw error banners with informative empty state when executors are offline ([ed8db49](https://github.com/abn/dbos-relay/commit/ed8db4956e54807b7a5b51ad28d2f5a467fb2c60))
* **dashboard:** replace regex build with robust bundler ([c041aff](https://github.com/abn/dbos-relay/commit/c041aff867e1787eae19ce888b358339645f42ea))
* **dashboard:** resolve authentication, fork, token types, and security headers ([0ce5f22](https://github.com/abn/dbos-relay/commit/0ce5f22768bf978d15d9095be9c01995cd5653dc))
* **dashboard:** satisfy craft floor font floor and remove side tab borders ([bd9b16d](https://github.com/abn/dbos-relay/commit/bd9b16dd4fb719fdead6b22e63d78ed74dda741c))
* **dashboard:** strip typescript member modifiers and regenerate bundle ([e9f85f2](https://github.com/abn/dbos-relay/commit/e9f85f20b6f5928e65aa310c27a927c56935cbb5))
* **dataplane:** align client aggregate output mapping with typed protocol rows ([876b0f4](https://github.com/abn/dbos-relay/commit/876b0f48d3d759cd672b156f618ba54ff97cfff5))
* **dataplane:** enforce filter parity on list workflows request ([ff091e0](https://github.com/abn/dbos-relay/commit/ff091e07269095d7d51abdf3f6d8eaa8e0c06ff7))
* **dataplane:** enforce filter parity, wire fields, and cancellation propagation ([533d27b](https://github.com/abn/dbos-relay/commit/533d27b7a04ae9117d18c21875271f8d0927186f))
* **dataplane:** implement bulk operations and single operation options ([abdd840](https://github.com/abn/dbos-relay/commit/abdd8404817f45583e8ad686995248420f4d8854))
* **dataplane:** increase client startup timeout and safeguard dead executor recovery ([42e4617](https://github.com/abn/dbos-relay/commit/42e46175a5a4ca8b2dd7e9353d04442440d3ea31))
* **dataplane:** map full workflow status fields in response body ([d8f9c41](https://github.com/abn/dbos-relay/commit/d8f9c41fb8cfec82d36123c29f1f383d3f928dc0))
* **dataplane:** propagate request context and connection limits to client ([191c813](https://github.com/abn/dbos-relay/commit/191c8135acbdaea52756c08625171edbca62ebf9))
* **dataplane:** resolve concurrent initialisation and missing aggregate operations ([294d8e4](https://github.com/abn/dbos-relay/commit/294d8e48774acadcc1a06263f0514591a1639a25))
* **declarative:** apply mutations transactionally and reconcile drift ([5ac1384](https://github.com/abn/dbos-relay/commit/5ac1384286dc10c775df63e35b3520531fb8c67c))
* **declarative:** reconcile alert rule types with openapi specification ([29df1ad](https://github.com/abn/dbos-relay/commit/29df1ad70d1967eae8b649bb57ca1f0da2393087))
* **ha:** address static analysis context and error check findings ([3e7a16b](https://github.com/abn/dbos-relay/commit/3e7a16b96a602839c2fcd3ae7cddc2aa003dfddd))
* **hub:** balance dispatch selection and retry on write failure ([4904ce7](https://github.com/abn/dbos-relay/commit/4904ce77e4cb8ece66e7c6165bd950534b5d3247))
* **hub:** enforce handshake read timeout and connection cleanup ([0c7cf71](https://github.com/abn/dbos-relay/commit/0c7cf71f76cde008121a699e87c254a1fc081d78))
* **hub:** enforce pong deadline and decouple write mutex ([6890e28](https://github.com/abn/dbos-relay/commit/6890e283ef23d70a2c1c6417573e8091bba970f2))
* **hub:** make ExecutorConn close idempotent and unregister identity-aware ([8417e61](https://github.com/abn/dbos-relay/commit/8417e61d8dfd579d31733cb5a2a75c548e079f13))
* **hub:** prevent multiplexer request id overwrite ([61229e2](https://github.com/abn/dbos-relay/commit/61229e2d9848dd5dae93eefe0b8a23679f41652e))
* **hub:** prevent workflow fork retries on dispatch timeout ([d6450eb](https://github.com/abn/dbos-relay/commit/d6450eb2edb2f4a8508e50379b253276756342a6))
* **hub:** raise websocket read limit ([6266792](https://github.com/abn/dbos-relay/commit/6266792173b8482e2feb17569cdff90b9ae8d267))
* **hub:** reject handshake on error_message or missing executor_id ([a0abc30](https://github.com/abn/dbos-relay/commit/a0abc30dde5c552d82579bf03df19d5304ead343))
* **hub:** rename unidiomatic ping interval constant ([bd47425](https://github.com/abn/dbos-relay/commit/bd4742557022a10df3086ad8dbc04b74c2954ad6))
* **hub:** safely drain registry during graceful shutdown ([152abde](https://github.com/abn/dbos-relay/commit/152abde47d06557a18718125f617fd2bcd2b7b32))
* **hub:** send websocket close frame on shutdown and bound handshake lifecycle ([69e8cdf](https://github.com/abn/dbos-relay/commit/69e8cdf27bc6b09cfb5f592143f162657bcd3c90))
* **hub:** touch api key last used only after full authentication and default nil logger ([e2ea366](https://github.com/abn/dbos-relay/commit/e2ea366e8ad2629a9eb3a9548a1ff82779267b46))
* **hub:** write and renew executor lease ownership ([0a182f1](https://github.com/abn/dbos-relay/commit/0a182f10161deced92c1f25f4a2e6b0ddbc1c9fd))
* **identity:** secure identity mutations and role management ([365845d](https://github.com/abn/dbos-relay/commit/365845d2b853e6cef985663008e15ee3cc223fee))
* **liveness:** resolve grace timer cancellation, dead sweeps, and cluster reconnect race ([62ebf17](https://github.com/abn/dbos-relay/commit/62ebf1713a755c4d2b3c7a5ced84ec501df2d9d8))
* **metrics:** authenticate metrics endpoints and sanitize labels ([a2fac5d](https://github.com/abn/dbos-relay/commit/a2fac5de02f6ba41effd6abf857451f082ea2561))
* **ops:** harden operational hygiene, migrations, and release pipeline ([a8e40f8](https://github.com/abn/dbos-relay/commit/a8e40f8a21dd13a3771e5083bf6c54ca3468e3e7))
* **protocol:** align MetricData shape with upstream schema ([d2c6f3a](https://github.com/abn/dbos-relay/commit/d2c6f3a978ffb23891e36f727af896091755e914))
* **protocol:** align wire field naming and complete golden test coverage ([6314de0](https://github.com/abn/dbos-relay/commit/6314de092470c12156ea5a0602c7e0037832d0fb))
* **protocol:** align wire types, decoding direction, and golden tests ([6ee108f](https://github.com/abn/dbos-relay/commit/6ee108f4167a54071afd4cdbd299cd631826eacf))
* **protocol:** resolve decoding direction misclassifications ([51eb638](https://github.com/abn/dbos-relay/commit/51eb6381e654279cc120c9d9c6e4fbf97658c0b6))
* resolve test suite regressions and enforce database validation ([32a63a1](https://github.com/abn/dbos-relay/commit/32a63a1c6b72c43ee3c5221ae2ec89891d872598))
* **router,api:** classify data plane and store errors with typed sentinels ([dda7ebe](https://github.com/abn/dbos-relay/commit/dda7ebe097900bb28e752bab084c0414c93e312b))
* **router:** bound peer forwarding fanout, deduplicate instances, and handle clock skew ([361083d](https://github.com/abn/dbos-relay/commit/361083da8a8342660f9c7a750a7267172d435e11))
* **router:** return 503 on unsupported fallback operations without live executors ([d874b1a](https://github.com/abn/dbos-relay/commit/d874b1a05aa100901e459e143c867a2e27a3469b))
* **router:** secure peer-forward endpoint ([8f2c007](https://github.com/abn/dbos-relay/commit/8f2c0074252a5b94b09ea167a95e9e99bf506a11))
* **site:** eliminate duplicate status column in child workflow SQL insert ([5831609](https://github.com/abn/dbos-relay/commit/583160938d52303a48083ffdf9744e4483052d67))
* **store:** remove deprecated godoc marker triggering staticcheck in test helpers ([f7ecb30](https://github.com/abn/dbos-relay/commit/f7ecb30bcce04c4ce1c144806a854bbc6731157f))
* **store:** use pgx/v5 database driver for golang-migrate ([d8d4562](https://github.com/abn/dbos-relay/commit/d8d4562f1da870936b25977f96f2fb3ae6ad171c))
* **test:** harden multi-sdk harness against db races ([ee71107](https://github.com/abn/dbos-relay/commit/ee71107067806b0c006488f825c952063c34cbd6))
* **verifysdk:** eliminate synthetic fallbacks, raw sql, and execute real conformance ([e72ffc1](https://github.com/abn/dbos-relay/commit/e72ffc11c75b59a25875cd19e42de734839b6bd6))

## Changelog

All notable changes to Relay will be documented in this file.
This changelog is automatically maintained by Release Please based on Conventional Commits.
