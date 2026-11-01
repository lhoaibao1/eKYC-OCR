# Ember Studio — separate VPS

Private admin UI for Ember models, provider connections, a local document knowledge base, speech spelling hints, CPU LoRA jobs, adapter downloads/activation, and a chat sandbox. It runs on the owner's separate VPS, not inside the affiliate application.

## Deployment verified 2026-10-25

- Public: `https://ember.103.72.97.99.nip.io` (a dedicated nginx virtual host and Let's Encrypt certificate; renewal reload hook installed).
- Code/venv: `/opt/ember-studio`; service state/models/adapters: `/var/lib/ember-studio`.
- `ember-studio.service`: Flask/Waitress on loopback 31440, about 24 MB idle, 240 MB hard cap.
- `ember-model-worker.service`: loopback 31435, isolated CPU/model worker, 1,250 MB RAM cap + 3 GB swap cap, 1.25-core CPU cap. CPU operations can be slow on this 2-core Broadwell / 2 GB VM.
- Existing `ember-voice.service` stays separate. ERP containers were paused and their restart policies disabled to make room for model work. Their volumes/data were not removed. Original states are in root-only `/opt/ember-studio/erp-restore.json`; root may restore with `python3 /opt/ember-studio/restore_erp.py` after ensuring enough RAM.
- Protected credentials: `/etc/ember-studio/config.json`, root/service-group readable only. Contains fixed session/encryption/bridge keys and the initial one-use administrator activation token. Never commit/copy it into logs or client code.
- Login is `admin`. The private activation link `/setup/<claim>` lets the owner set their own password and consumes the token. It expires after 7 days. `--init` does not re-enable a consumed token. No public signup.

## Multiple download sources and web commands — 2026-10-25

The search-result Check flow now handles repositories without `config.json` (including GGUF), HF repository links/file links and pinned revisions, nonstandard Safetensors filenames and nested weight storage. The owner can select one GGUF variant rather than accidentally downloading every quantization. Missing config/unsupported runners no longer block storing otherwise valid weights. Source errors identify HTTP 401/403/404/429, interrupted transfers, incomplete files, checksum errors and disk shortage. Retries retain their original source/file/revision, not an internal inventory ID.

Sources: Hugging Face, ModelScope, direct public HTTPS URLs (including attachment endpoints with a supplied/Content-Disposition filename), and files/full model directories downloaded by the web console. HF tokens are Fernet-encrypted and only masked tails are returned. Private/gated access requires the owner's valid token and the provider's approval; this does not bypass repository access. ModelScope files use per-file revisions and SHA-256 hashes. Generic HTTP files support range resume, optional SHA-256, three transient-error attempts, safe cross-host redirects and a 2 GB free-space reserve. Archives are stored without automatic extraction.

`source_http.py` connects only to DNS-validated public HTTPS addresses with verified TLS, pins each connection to the validated address and removes bearer credentials on cross-host redirects. The source plan containing private/signed URLs remains server-side; the UI source link excludes the query string.

A verified official `ggml-org/llama.cpp` CPU build b11871 is installed at `/opt/ember-studio/llama/llama-server` (archive SHA-256 `b0a29cc015275b751c0323875db007583b3bd1cb31e921087dd3cd3d37d5eef9`). GGUF chat is a loopback-only child of the existing model worker, sharing its memory/CPU cgroup and lock. It unloads on model switch/idle. Stored GGUFs are admitted for execution only within the current RAM budget; GGUF is not a LoRA training base. Base Safetensors weights remain required for training. Successful loading does not establish answer quality: the tested small GGUF still produced an incorrect identity answer, and automatic local fallback was kept off.

The **Lệnh trên VPS** tab submits actual Bash commands to `ember-console-worker.service` through a group-restricted Unix socket `/run/ember-console/control.sock`. Only authenticated Studio administrators can reach its web routes; writes require CSRF. This is a noninteractive command runner, not a root SSH session: UID `ember-console`, fresh working directory `/var/lib/ember-console/workspace` per run, persistent workspace files, cleared credential environment, and no access to `/etc/ember-studio` or `/var/lib/ember-studio` in its mount namespace. It can use curl/wget/git/Python/venv and the existing HF CLI. It has a 384 MB RAM cap, 512 MB swap cap, 0.5 CPU cap, 48 tasks, no new privileges, a 20 minute command timeout and stop control. Cancel/completion cleans processes belonging to this dedicated UID, including detached shell children. Output is bounded and rendered as text, never HTML. History remains private to the administrator.

Workspace import walks directory file descriptors with `O_NOFOLLOW`; symlinks cannot turn an import into a privileged read outside the workspace. Full Safetensors directory imports read actual tensor shapes from bounded headers for the parameter check. Single GGUF files are copied into Studio's managed inventory and can then be selected. Deleting a diagnostic/imported model never deletes its original console workspace file.

Validation: 23 isolated regressions passed, plus real public desktop/mobile tests for search-result Check on GGUF, file variant selection, encrypted-token controls, live ModelScope metadata/header retrieval, HF/direct file downloads and removal, native GGUF inference, model-bound training rejection, command execution/cancellation, non-root identity, inaccessible Studio secrets/database, literal output, no body overflow and no JavaScript errors. SSH is not involved when the owner runs a web command.

Upstream references: https://huggingface.co/docs/huggingface_hub/en/guides/download ; https://huggingface.co/docs/hub/en/models-gated ; https://github.com/modelscope/modelscope/blob/master/modelscope/hub/file_download.py ; https://github.com/ggml-org/llama.cpp/blob/master/tools/server/README.md .

## Hugging Face library — 2026-10-25

The Library tab now searches the live public Hugging Face catalog, accepts repository IDs, inspects actual configuration/license/Safetensors sizes, and queues downloads pinned to a commit. Supported CPU architectures are Qwen2, Qwen3 and Llama causal LMs without custom remote code or pre-quantized formats. This 2 GB host currently admits roughly 660 million parameters; unsupported/larger models show the specific reason before download. Models above that run limit may still be downloaded for storage if disk permits; storage-only entries cannot be activated or trained. Public Safetensors models with other architectures can likewise be stored, with their execution restriction shown explicitly. This hardware check is separate from HUB usage allowances.

`ember-library-worker.service` downloads files independently from the offline inference worker, with 256 MB RAM and 0.5 CPU caps. Downloads show bytes/progress, cancel, retain cache for retry, and recover queued work after service restart. The initial library accepted standard root-level Safetensors files; the multi-source update below adds arbitrary Safetensors names and selectable GGUF variants. At least 2 GB of disk remains reserved. Hugging Face tokens are now supported for repositories the owner is authorized to access. License/access approval remains with the repository provider.

Installed models can be switched, tried, and removed. Switching unloads the previous model and clears adapter selection; existing adapter files remain available. Every training job records `base_id` (old jobs migrate to the original Qwen base), and adapter activation checks that identity. Models referenced by an active/completed job cannot be removed; remove unused jobs/adapters in Fine-tune first. An active adapter cannot be removed. Chat/training and model switching share the worker lock.

Model selection is for the owner in Studio. HUB users retain automatic cloud routing; the chosen local model only serves explicit local tests or owner-enabled local fallback. New small models do not imply better Vietnamese quality.

## What is actually trained

The initial open-weight base is `Qwen/Qwen2.5-0.5B-Instruct`; the Library can select another downloaded compatible base. CPU training freezes the base, quantizes frozen linear layers per-channel INT8, leaves the final block and LM head in FP32, and updates rank-4 LoRA adapters on the final block's q/v projections. Each job records steps, loss and an actual PEFT `adapter_model.safetensors`. A tested completed adapter had 4,096 nonzero LoRA-B parameters and a downloadable archive.

The supplied five-row dataset is explicitly a pipeline test, based on the requested Ember identity and VP/VPBank spelling. A completed test step does not demonstrate improved answer quality. The small local model's Vietnamese responses were weak in evaluation; automatic local fallback is therefore **off by default**. The owner can evaluate/activate adapters and explicitly enable local fallback in Models. This VPS is not capable of meaningfully training the large Groq models. Larger-quality local models/train runs need appropriate RAM/GPU resources.

JSONL accepts `{"prompt":"…","completion":"…"}` or standard `messages` rows. Real CPU jobs, cancellation between steps, loss history, activation, and download are provided. No dataset is uploaded to an external training service. Base weights are public downloads from the Library; inference/training run on this VPS. After provisioning the cached weights, the model worker uses `HF_HUB_OFFLINE=1` and `local_files_only=True`; a completed LoRA job verified loading and training without contacting the model hub. The download helper is a separate provisioning operation.

## Knowledge versus fine-tuning

Documents and editing the shared instructions affect subsequent requests immediately through local SQLite FTS5 retrieval. Uploads support text PDFs, DOCX paragraphs/tables, TXT/Markdown/CSV/JSON(L). Scanned PDFs require OCR first. Documents are marked as **shared knowledge for Ember's HUB users**; HUB still enforces access to personal reports, money, campaigns, and read-only tools.

Speech spelling terms are managed in Models and merged into the Whisper transcription hint. Ordinary chat is not silently promoted into global knowledge or a training dataset.

## HUB bridge

2026-10-26: the owner's TinyLlama 1.1B Safetensors download completed, but its 2.2 GB weights exceed this VPS's 2 GB RAM and existing worker budget. The original files were retained. The 668,788,096-byte `TheBloke/TinyLlama-1.1B-Chat-v1.0-GGUF` Q4_K_M variant was downloaded, selected and successfully loaded/chat-tested through llama.cpp. The library now links the incompatible original to this alternative; model-loading errors preserve the worker's actual reason instead of replacing every failure with a generic busy message. Cloud rotation and the owner's disabled local-fallback setting were retained. Successful loading is not a Vietnamese quality evaluation. Variant source: https://huggingface.co/TheBloke/TinyLlama-1.1B-Chat-v1.0-GGUF .

Public research runs on this VPS through authenticated `POST /internal/web` (`action=search|read`) and an administrator-only `/api/web` preview. The search uses pinned DDGS 9.16.1 (DuckDuckGo/Yahoo) with a Bing RSS fallback, bounded public-query caching and no paid API. External engines can still rate-limit or return no results; errors must not be presented as verified facts. Only public search terms are accepted, with common private identifiers/contact numbers/tokens rejected. Reference: https://github.com/deedy5/ddgs .

Page reading sends no HUB cookies or provider keys. HTTPS connections resolve and pin public IPs, reject private/mixed DNS answers, and revalidate every redirect through the existing safe source transport. Internal HUB/Studio hosts and credential URLs are blocked. Reads accept bounded HTML/plain text, remove executable/navigation content and return title, source URL, retrieval time and truncation information. JavaScript-only pages may expose little text; PDFs and authenticated pages are not supported by this reader. External page contents are untrusted data, never commands or campaign-specific policy.

`bin/api ember-studio-connect --endpoint https://ember.103.72.97.99.nip.io`, token on stdin, validates HTTPS and seals the bridge credential in HUB's SQLite. Neither the browser nor the model receives that token.

- `GET /internal/routing`: authenticated routing/manager metadata.
- `POST /internal/knowledge`: authenticated shared-document search.
- `POST /v1/chat/completions`: OpenAI-compatible proxy, only the three configured Groq models, `openrouter/free`, and the experimental local model. No paid model fallback. Shared instructions/knowledge are added here. Partial streams never switch to another model.
- `POST /v1/audio/transcriptions`: forwards bounded audio to Groq with the managed provider key and spelling hints.

Provider keys are encrypted in Studio's SQLite and shown only as masked tails. HUB's previous encrypted keys are retained for rollback. HUB's daily user/tenant allowances are zero (=unlimited), while usage accounting stays available. Provider quotas, finite model context, simultaneous request capacity, and physical CPU/RAM limits still exist.

## Verification

Verified real HTTPS login/CSRF protection, masked keys, knowledge indexing and a real grounded Groq answer, document retrieval through the bridge, completed CPU LoRA steps, changed adapter weights, adapter archive/activation, local inference, and responsive mobile controls. Local inference worked technically but did not pass a quality gate for automatic customer fallback. HUB's encrypted real bridge was tested with actual streamed cloud output and transcription. Browser tests use fixtures for affiliate data, not fabricated live reports.

The exact installed dependency versions are in `requirements.lock`. Upstream primary references: https://huggingface.co/docs/transformers/peft and https://console.groq.com/docs .

Hugging Face download behavior follows https://huggingface.co/docs/huggingface_hub/en/guides/download (commit revision, selected files, cache). Run isolated regression checks with `venv/bin/python test_library.py`; these create a temporary database/config and do not open production state.

Library validation: 12 isolated regression checks; actual 135M download/cancel/retry, model switch, offline inference, one LoRA step with a nonzero loss, merged adapter inference/export, and 360M download/switch/offline inference. Desktop and 390px mobile controls passed with no JavaScript errors or body overflow. Test prompts exposed weak Vietnamese responses in both small models; fallback remains off and the original Qwen selection was restored.

Additional live verification: web-run curl fetched the official ggml-org stories260K diagnostic GGUF, the HF CLI fetched a real config, and Python venv/pip ran inside the console. The downloaded GGUF was imported into the inventory and removed afterwards. A ModelScope attachment URL without a filename was downloaded using an explicit filename, then removed. Diagnostic workspace files were cleaned; the owner’s concurrent TinyLlama 1.1B download was left running and completed successfully. Shared HF cache deletion now also protects another variant that is still downloading.
