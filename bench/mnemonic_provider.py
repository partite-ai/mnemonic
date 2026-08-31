"""Mnemonic memory provider for the Agent Memory Benchmark.

The memory engine is Go. This provider starts `amb serve` once for a whole run
and speaks to it over its input and output: one JSON object to a line, each
request numbered and each answer carrying the number of the request it answers.
One process for a run keeps the store open, keeps the background workers
running, and keeps a model client warm.

Source of truth for this file is `bench/mnemonic_provider.py` in the mnemonic
repository. `bench/install.py` copies it here and registers it.

Environment
-----------
MNEMONIC_AMB          path to the `amb` binary. Defaults to a build of
                      ./cmd/amb inside MNEMONIC_REPO.
MNEMONIC_REPO         the mnemonic checkout, for that build.
MNEMONIC_BUDGET       token budget of a recall (default 4000).
MNEMONIC_K            largest number of memories a recall returns. It replaces
                      the number the benchmark asked for.
MNEMONIC_TYPES        kinds of record to search: chunk, fact, or both,
                      separated by commas. Empty searches every kind.
MNEMONIC_TURNS        0 ingests each session of a dataset whole. The default
                      splits it into its turns, because a document of mnemonic
                      is one turn.
MNEMONIC_WORKERS      how many pieces of work run at once. This provider raises
                      mnemonic's default of four, because extraction waits on a
                      model rather than on the processor.
MNEMONIC_EXTRACT_MODEL  the model that reads chunks into facts. Extraction runs
                      only when this is set, and the store holds no facts
                      without it.
MNEMONIC_EXTRACT_PROVIDER  which API extraction calls: anthropic or openai.
                      Default anthropic.
OPENAI_API_KEY        the key the embedder uses, and the extractor when the
                      provider is openai. A run without it searches words and
                      not meaning.
ANTHROPIC_API_KEY     the key the extractor uses when the provider is anthropic.

Every other flag of `amb` has an environment variable of the same shape, and
the provider passes the environment through.
"""

import datetime
import json
import os
import re
import shutil
import subprocess
import threading
from pathlib import Path

from ..models import Document
from .base import MemoryProvider


# Separates the identity of a session from the identity of a turn within it. It
# is a character that no dataset uses in an identity of its own.
_TURN_MARK = "\u00b6"


class _Dead(RuntimeError):
    """The engine process stopped."""


class _Engine:
    """One `amb serve` process, and the requests in flight against it."""

    def __init__(self, argv: list[str], env: dict[str, str] | None = None) -> None:
        self._proc = subprocess.Popen(
            argv,
            stdin=subprocess.PIPE,
            stdout=subprocess.PIPE,
            stderr=None,  # straight to the console, where the run's log is
            env=env,
            text=True,
            bufsize=1,
        )
        self._next_id = 0
        self._send = threading.Lock()
        self._pending: dict[int, threading.Event] = {}
        self._answers: dict[int, dict] = {}
        self._guard = threading.Lock()
        self._reader = threading.Thread(target=self._read, daemon=True)
        self._reader.start()

    def _read(self) -> None:
        """Take answers off the output and wake whoever is waiting for each.

        This reads a line at a time rather than iterating the stream. Iteration
        reads ahead, and an answer then waits in that buffer until the engine
        writes the next one — which shows up as several recalls that all return
        at the moment one of them finishes.
        """
        try:
            while True:
                line = self._proc.stdout.readline()
                if not line:
                    return
                line = line.strip()
                if not line:
                    continue
                try:
                    answer = json.loads(line)
                except json.JSONDecodeError:
                    # The engine writes its own diagnostics to stderr, so a line
                    # here that is not JSON is worth showing rather than losing.
                    print(f"[mnemonic] {line}")
                    continue
                with self._guard:
                    self._answers[answer.get("id", 0)] = answer
                    waiting = self._pending.get(answer.get("id", 0))
                if waiting:
                    waiting.set()
        finally:
            # Wake everyone still waiting, so a process that died fails its
            # requests instead of hanging the run.
            with self._guard:
                waiters = list(self._pending.values())
            for w in waiters:
                w.set()

    def call(self, op: str, arg: dict | None = None, timeout: float | None = None) -> dict:
        """Run one operation and return its result."""
        with self._send:
            self._next_id += 1
            number = self._next_id
            done = threading.Event()
            with self._guard:
                self._pending[number] = done
            request = json.dumps({"id": number, "op": op, "arg": arg or {}})
            if self._proc.poll() is not None:
                raise _Dead(f"the engine stopped before {op} (code {self._proc.returncode})")
            self._proc.stdin.write(request + "\n")
            self._proc.stdin.flush()

        if not done.wait(timeout):
            raise TimeoutError(f"{op} did not answer within {timeout}s")
        with self._guard:
            self._pending.pop(number, None)
            answer = self._answers.pop(number, None)
        if answer is None:
            raise _Dead(f"the engine stopped during {op} (code {self._proc.poll()})")
        if not answer.get("ok"):
            raise RuntimeError(f"mnemonic {op} failed: {answer.get('error')}")
        return answer.get("result") or {}

    def stop(self) -> None:
        """Close the store and wait for the process."""
        try:
            self.call("close", timeout=120)
        except Exception:
            pass
        try:
            if self._proc.stdin:
                self._proc.stdin.close()
            self._proc.wait(timeout=60)
        except Exception:
            self._proc.kill()


# How many pieces of work the engine runs at once during a benchmark. Mnemonic
# defaults to four, which suits a library embedded in somebody's application.
# Extraction waits on a model for seconds at a time and uses no processor while
# it does, so a benchmark raises it: the work is one request each, and the limit
# that matters is the rate the model allows rather than this number.
#
# Nothing here backs off from a rate limit yet. See PARKINGLOT.txt.
_WORKERS = "16"


def _engine_env() -> dict[str, str]:
    """Return the environment to start the engine with."""
    env = dict(os.environ)
    env.setdefault("MNEMONIC_WORKERS", _WORKERS)
    return env


def _binary() -> list[str]:
    """Return the command that starts the engine.

    A path in MNEMONIC_AMB is taken as it is. Otherwise the repository is built,
    which keeps a run from measuring a binary older than the code.
    """
    named = os.environ.get("MNEMONIC_AMB")
    if named:
        return [named, "serve"]
    found = shutil.which("amb")
    if found and not os.environ.get("MNEMONIC_REPO"):
        return [found, "serve"]

    repo = Path(os.environ.get("MNEMONIC_REPO", "")).expanduser()
    if not repo.is_dir():
        raise RuntimeError(
            "no mnemonic engine: set MNEMONIC_AMB to the `amb` binary, "
            "or MNEMONIC_REPO to the mnemonic checkout to build it from"
        )
    built = repo / "bin" / "amb"
    built.parent.mkdir(parents=True, exist_ok=True)
    subprocess.run(
        ["go", "build", "-o", str(built), "./cmd/amb"],
        cwd=repo, check=True,
    )
    return [str(built), "serve"]


_HAS_WHEN = re.compile(r"(?:^|\| )When: ")


def _observed(text: str, at: str | None, kind: str = "") -> str:
    """Return the text of a memory with the date it was observed, when it holds
    no date of its own.

    The benchmark renders the content of a memory into the answer context and
    drops its timestamp, so a memory that states no time reaches the model with
    nothing to place it in time. "The user adopted a dog" is then unanswerable
    for a question that asks when.

    A memory that already states a "When" is left alone. Its own date is the
    date the claim happened on, which is what a question asks about; the date it
    was observed on is a different day, and two dates in one memory invite the
    model to answer with the wrong one.

    An observation is never stamped. Its timestamp is the day consolidation last
    wrote it, which is the day of the run and says nothing about when anything
    happened, so stamping one puts today's date on a claim about 2023. The dates
    of an observation belong in its text, and the consolidation prompt puts them
    there.
    """
    if kind == "observation" or not at or _HAS_WHEN.search(text):
        return text
    try:
        when = datetime.datetime.fromisoformat(at.replace("Z", "+00:00"))
    except ValueError:
        return text
    return f"{text} | Observed at: {when.strftime('%-d %B %Y')}"


# What each class of claim is about, as the answer model reads it.
#
# A class says what a claim is about and not who said it: experience is a claim
# about the agent, and world is a claim about anything else, which in a
# conversation dataset is the person it is talking to. The labels say that in
# the terms the question is asked in, because a question of these benchmarks is
# the user asking about their own history: "have I integrated Flask-Login" is
# answered by what the user did, and "what did you suggest" by what the
# assistant did.
_SOURCES = {
    "experience": "assistant response",
    "world": "user input",
}


def _sourced(text: str, klass: str, sequence: list[int], unit: str) -> str:
    """Return the text of a memory with a line saying whose it is and when in
    the conversation it was said.

    Without the first the two classes read alike. "Flask-Login was integrated
    for session management" is a claim about the user in one class and about the
    assistant in the other, and a model that cannot tell them apart answers a
    question about one with the other.

    The second is the order the content was said in, which no date gives: the
    turns of one session share a day, and two claims that disagree are settled
    by which came later. A memory of several turns states the span it covers.

    A memory of no class and no sequence is left alone.
    """
    parts = []
    if source := _SOURCES.get(klass):
        parts.append(f"Source: {source}")
    if sequence:
        first, last = sequence[0], sequence[-1]
        if first == last:
            parts.append(f"{unit} {first}")
        else:
            parts.append(f"{unit}s {first}-{last}")
    if not parts:
        return text
    return f"{', '.join(parts)}\n{text}"


def _conversation_of(doc) -> str:
    """Return the conversation a document belongs to, or "" for its unit.

    The time of the document is the key: documents that state the same time are
    one occasion, and a document that states none takes the conversation of its
    unit. A window reads the chunks before one chunk in the same conversation,
    so this decides what a chunk is read beside.

    Two datasets need opposite answers and this gives both. LoComo dates each
    session on its own day, so each stands alone: the end of one beside the
    start of the next would give a claim of one session the date of the other.
    BEAM cuts one session into documents of a hundred thousand characters and
    dates them all from the same anchor, so they stay one conversation and a
    window crosses the join, which it must: the second opens in the middle of
    the turn the first ended on.
    """
    return doc.timestamp or ""


def _format_of(content: str) -> str:
    """Return the format to ingest content in.

    Several datasets hold each session as a JSON array of turns. Mnemonic reads
    a document in the format the application declares and guesses nothing from
    the bytes, so the guess is made here: a document read as text is cut
    wherever the characters run out, and an array read as json is cut between
    whole turns.
    """
    head = content.lstrip()[:1]
    if head not in ("[", "{"):
        return "text"
    try:
        json.loads(content)
    except (json.JSONDecodeError, ValueError):
        return "text"
    return "json"


# The keys a turn of a conversation states its parts under. The datasets do not
# agree on any of them, so each is tried in turn.
_TEXT_KEYS = ("text", "content", "message", "value")
_SPEAKER_KEYS = ("speaker", "role", "name", "author", "from")

# The speaker names that mean the agent rather than a person. A claim about the
# agent is an experience fact, and a claim about anybody else is a world fact.
_AGENT_NAMES = frozenset({"assistant", "agent", "ai", "bot", "system", "model"})


def _turn_text(turn: dict) -> str:
    """Return what a turn says, and an empty string for a turn that says nothing.

    A caption of an image is part of what the turn holds, so it is kept with the
    text rather than dropped.
    """
    text = ""
    for key in _TEXT_KEYS:
        value = turn.get(key)
        if isinstance(value, str) and value.strip():
            text = value.strip()
            break
    caption = turn.get("blip_caption")
    if isinstance(caption, str) and caption.strip():
        text = f"{text}\n[image: {caption.strip()}]" if text else f"[image: {caption.strip()}]"
    return text


def _turns_of(doc) -> list[dict] | None:
    """Return the turns of a document, or None when it holds none.

    A dataset states them in `messages`. LoComo and LongMemEval instead put the
    same list in the content as JSON, so that is read too. A document whose
    content is one text, such as a PrecisionMemBench belief, holds no turns and
    is ingested whole.
    """
    if isinstance(doc.messages, list) and doc.messages:
        turns = doc.messages
    else:
        content = (doc.content or "").lstrip()
        if not content.startswith("["):
            return None
        try:
            turns = json.loads(doc.content)
        except (json.JSONDecodeError, ValueError):
            return None
    if not isinstance(turns, list) or not turns:
        return None
    if not all(isinstance(t, dict) for t in turns):
        return None
    if not any(_turn_text(t) for t in turns):
        return None
    return turns


def _as_documents(doc, split_turns: bool) -> list[dict]:
    """Return the documents to ingest for one document of the benchmark.

    A document of mnemonic is one turn: it holds one speaker, it takes its place
    in its conversation from its sequence, and extraction reads one of them at a
    time. A dataset hands over a whole session instead, so a session is split
    here and each turn is ingested on its own. Extraction then reads one turn
    with the name of who said it, in place of a block of turns with the names
    buried in it.

    The identity of each turn holds the identity the dataset gave the session,
    so a recall still says which document an answer came from.

    A document that states a time is its own conversation, and one that states
    none belongs to the conversation of its unit. A window reads the chunks
    before one chunk in the same conversation, so what this decides is what a
    chunk is read beside.

    A dataset that dates each document is saying they are separate occasions:
    LoComo sessions stand weeks apart, and the end of one beside the start of
    the next gives a claim of one session the date of the other. A dataset that
    dates none is saying the opposite. BEAM cuts one continuous exchange into
    documents of a hundred thousand characters, and the second opens in the
    middle of the turn the first ended on, so a window must cross that join.
    """
    turns = _turns_of(doc) if split_turns else None
    if turns is None:
        content = doc.content or ""
        return [{
            "id": doc.id,
            "content": content,
            "format": _format_of(content),
            "timestamp": doc.timestamp or "",
            "context": doc.context or "",
            "tags": doc.tags or [],
            "conversation": _conversation_of(doc),
        }]

    out = []
    for i, turn in enumerate(turns):
        text = _turn_text(turn)
        if not text:
            continue
        speaker = ""
        for key in _SPEAKER_KEYS:
            value = turn.get(key)
            if isinstance(value, str) and value.strip():
                speaker = value.strip()
                break
        # A turn of the dataset may name itself; that name is kept, so the same
        # turn ingested again takes the same identity.
        own = turn.get("dia_id") or turn.get("id") or i
        out.append({
            "id": f"{doc.id}{_TURN_MARK}{own}",
            "content": text,
            "format": "text",
            "timestamp": doc.timestamp or "",
            # The session is a tag, so a turn stays traceable to it without the
            # context being repeated in the text of every turn of the session.
            "tags": (doc.tags or []) + [doc.id],
            "conversation": _conversation_of(doc),
            "speaker": {
                "name": speaker,
                "role": "agent" if speaker.lower() in _AGENT_NAMES else "external",
            },
        })
    return out


def _source_of(external_id: str) -> str:
    """Return the document of the dataset that an ingested turn came from."""
    return external_id.split(_TURN_MARK, 1)[0]


class MnemonicMemoryProvider(MemoryProvider):
    name = "mnemonic"
    description = (
        "Mnemonic: a Go memory engine over SQLite. Ingest distils documents into "
        "facts; a recall fuses a search over words, a search over meaning, a walk "
        "of the entity graph and a search over time, and packs the result into a "
        "token budget."
    )
    kind = "local"
    link = "https://github.com/partite-ai/mnemonic"
    concurrency = 4
    supports_filters = False

    def __init__(self) -> None:
        self._engine: _Engine | None = None
        self._budget = int(os.environ.get("MNEMONIC_BUDGET", "4000"))
        # The benchmark states how many memories it wants. MNEMONIC_K replaces
        # that number, so a run can be tuned without editing the harness, and
        # nothing raises it above what was asked for by default.
        named = os.environ.get("MNEMONIC_K")
        self._k = int(named) if named else None
        # A session is split into its turns, because a document of mnemonic is
        # one turn. MNEMONIC_TURNS=0 ingests each session whole instead.
        self._turns = os.environ.get("MNEMONIC_TURNS", "1") != "0"
        self._types = [t for t in os.environ.get("MNEMONIC_TYPES", "").split(",") if t]
        self._store: str | None = None

    # ---- lifecycle ---------------------------------------------------

    def initialize(self) -> None:
        if self._engine is None:
            self._engine = _Engine(_binary(), env=_engine_env())

    def prepare(self, store_dir: Path, unit_ids: set[str] | None = None, reset: bool = True) -> None:
        self.initialize()
        # MNEMONIC_DB names a PostgreSQL database to run against. One database
        # serves the whole run, so the name of the run does not choose it the
        # way the directory of a file store does; a run that resets empties
        # what the database holds and keeps its schema.
        named = os.environ.get("MNEMONIC_DB", "")
        if named.startswith("postgres://") or named.startswith("postgresql://"):
            self._store = named
        else:
            store_dir.mkdir(parents=True, exist_ok=True)
            self._store = str(store_dir / "mnemonic.db")
        self._engine.call("open", {"db": self._store, "reset": reset}, timeout=300)

    def cleanup(self) -> None:
        if self._engine is not None:
            self._engine.stop()
            self._engine = None

    # ---- ingest ------------------------------------------------------

    def ingest(self, documents: list[Document]) -> None:
        """Ingest documents, one request for each isolation unit.

        The request returns when the embedding and the extraction that the
        ingest queued are done, so the time the benchmark records for ingestion
        is the whole cost of taking the documents in — not the cost of writing
        them and leaving the work for later.
        """
        if self._engine is None:
            raise RuntimeError("no engine: prepare() was not called")

        by_unit: dict[str, list[dict]] = {}
        for doc in documents:
            unit = doc.user_id or "default"
            by_unit.setdefault(unit, []).extend(_as_documents(doc, self._turns))

        for unit, docs in by_unit.items():
            result = self._engine.call("ingest", {"unit": unit, "documents": docs})
            # What each phase cost, so a slow run says where the time went.
            print(
                f"[mnemonic] {unit}: ingest {result.get('ingest_ms', 0) / 1000:.0f}s, "
                f"drain {result.get('drain_ms', 0) / 1000:.0f}s, "
                f"consolidate {result.get('consolidate_ms', 0) / 1000:.0f}s "
                f"({result.get('chunks', 0)} chunks, {result.get('facts', 0)} facts, "
                f"{result.get('observations', 0)} observations, "
                f"{result.get('calls', 0)} consolidation calls)"
            )
            if result.get("timeout"):
                print(
                    f"[mnemonic] WARNING: {unit} still had "
                    f"{result.get('parked', 0)} pieces of work queued when the "
                    f"drain gave up; its memory is incomplete"
                )
            if result.get("failed"):
                print(f"[mnemonic] {unit}: {result['failed']} jobs were set aside")
            if result.get("consolidate_error"):
                print(
                    f"[mnemonic] WARNING: consolidation of {unit} stopped: "
                    f"{result['consolidate_error']}; the facts it did not read "
                    f"are still pending and its observations are incomplete"
                )
            if result.get("unassigned"):
                print(
                    f"[mnemonic] WARNING: {unit} left {result['unassigned']} facts "
                    f"under no observation; a recall over observations cannot "
                    f"return what they say"
                )

    # ---- retrieve ----------------------------------------------------

    def retrieve(
        self,
        query: str,
        k: int = 10,
        user_id: str | None = None,
        query_timestamp: str | None = None,
    ) -> tuple[list[Document], dict | None]:
        if self._engine is None:
            raise RuntimeError("no engine: prepare() was not called")

        arg = {
            "unit": user_id or "default",
            "query": query,
            "k": self._k or k,
            "budget": self._budget,
        }
        if self._types:
            arg["types"] = self._types

        # A recall states no time. To mnemonic, "at" means "this question is
        # about events near this time", and it turns on a search by time. The
        # benchmark gives the moment a question was put, which is a different
        # thing: a LoComo question asks what somebody did, not what they did
        # around a date. Passing it makes the search by time answer every
        # question, and what it returns displaces what the other searches found.
        result = self._engine.call("recall", arg)
        documents = [
            Document(
                id=m["id"],
                content=_sourced(
                    _observed(m["text"], m.get("at"), m.get("type", "")),
                    m.get("class", ""),
                    m.get("sequence") or [],
                    "Turn" if self._turns else "Document",
                ),
                user_id=user_id,
                timestamp=m.get("at"),
                source_ids=[_source_of(x) for x in (m.get("source_ids") or [])],
            )
            for m in result.get("memories", [])
        ]
        return documents, result
