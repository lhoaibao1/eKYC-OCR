# Ember Vietnamese speech

HUB uses automatic AI rotation for chat; this separate service only turns text into speech. Its public voice catalog is `backend/server/ember_voices.json` (embedded by Go). Copy that exact file to `/opt/ember-voice/voices.json` when deploying the Python service.

There are ten online Microsoft neural voices: Vietnamese Hoài My/Nam Minh and eight multilingual voices. Their availability was checked against the actual Edge voice catalog and their Vietnamese greetings were transcribed before rollout. `edge-tts==7.3.1` uses the online service; it requires network access and sends only the text being read to Microsoft. This is not a local model or a guaranteed upstream service. The selected online voice falls back to a local voice on an upstream failure; `X-Ember-Voice-Fallback: 1` makes that visible in HUB.

Three local Vietnamese NGHI/Piper voices are retained as fallback. Only those three small models are warmed in memory. Rate 0.7–1.5 is applied by the speech engine, rather than speeding up playback and changing its pitch. Two speech requests may run concurrently; local inference is serialized. The systemd unit caps CPU to 1.5 cores and memory to 800 MB. ERPNext remains independent and installed.

Install the pinned requirements into the service venv. Run `python download_models.py` from the service directory to fetch the three fixed local models. `python server.py --models models --greetings greetings` renders the fixed public greeting for every real voice and fails if an online greeting used a fallback. Only these fixed greetings are kept on disk/cached; ordinary answer text/audio and microphone recordings are not stored.

The server listens on TLS port 30443. `/healthz`, `/v1/voices`, `/v1/speech` require a bearer token. The token and TLS key live under `/etc/ember-voice/`, readable by root/service group only. Logs contain voice, timing and error type, never input text or authorization. Connect HUB with the operator command `bin/api ember-voice-connect --endpoint https://VOICE_IP:30443 --ca /path/to/public-certificate.pem`, passing the token on stdin. HUB pins TLS and stores the token encrypted in SQLite. No browser receives the private endpoint/token.

Primary sources: https://github.com/rany2/edge-tts , https://learn.microsoft.com/en-us/azure/ai-services/speech-service/language-support?tabs=text-to-speech , https://github.com/nghimestudio/nghitts , https://github.com/OHF-Voice/piper1-gpl . Preserve upstream licenses if redistributing models or software.
