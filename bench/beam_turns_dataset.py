"""BEAM, ingested as turns rather than as blocks of text.

The dataset that ships with the benchmark renders a whole session into one
string — every turn prefixed with its role, its time anchor and its number,
joined by blank lines — and then cuts that string into documents of a hundred
thousand characters. A provider that reads the text has to find the turn
boundaries again, and a chunker that splits on length alone puts the words of
one speaker under the name of another.

This subclass writes the same documents and fills `messages` with the turns
they hold. A provider that reads structured turns takes one turn at a time,
with the role that said it; a provider that reads text sees exactly what it saw
before, so nothing else in the benchmark changes.
"""
from memory_bench.dataset.beam import BEAMDataset, _anchor_to_iso
from memory_bench.models import Document

# What one document may come to in characters, from the dataset this extends.
_MAX_DOC_CHARS = 100_000


class BEAMTurnsDataset(BEAMDataset):
    """BEAM with the turns of each document kept beside its text."""

    name = "beamturns"
    description = "BEAM, with each document carrying the turns it holds."

    def load_documents(
        self,
        split: str,
        category: str | None = None,
        limit: int | None = None,
        ids: set[str] | None = None,
        user_ids: set[str] | None = None,
    ) -> list[Document]:
        data = self._load_raw(split)
        documents: list[Document] = []

        for item in data:
            conv_id = str(item.get("conversation_id", f"conv_{len(documents)}"))
            if user_ids is not None and conv_id not in user_ids:
                continue
            if ids is not None and conv_id not in ids:
                continue

            chat = item.get("chat", [])
            user_profile = item.get("user_profile") or {}
            user_info = user_profile.get("user_info", "")
            base_context = f"Conversation {conv_id}" + (f" — {user_info}" if user_info else "")

            sessions = [s for s in chat if isinstance(s, list)]
            if not sessions:
                # A structure the dataset did not expect, such as BEAM-10M flat
                # turns. The turns are still gathered, so a provider that reads
                # them is no worse off than one that reads the text.
                documents.append(Document(
                    id=conv_id,
                    content=self._format_chat(chat),
                    messages=list(self._iter_turns(chat)),
                    user_id=conv_id,
                    context=base_context,
                ))
                continue

            doc_idx = 0
            for s_idx, session in enumerate(sessions):
                turns = [t for t in session if isinstance(t, dict) and "role" in t]
                session_anchor = _anchor_to_iso(
                    next((t.get("time_anchor") for t in session
                          if isinstance(t, dict) and t.get("time_anchor")), None))
                chunk_start = 0
                while chunk_start < max(1, len(turns)):
                    chunk_end = chunk_start + 1
                    while chunk_end < len(turns):
                        candidate = self._format_chat([turns[chunk_start:chunk_end + 1]])
                        if len(candidate) > _MAX_DOC_CHARS:
                            break
                        chunk_end += 1
                    chunk_turns = turns[chunk_start:chunk_end]
                    if not chunk_turns:
                        break
                    chunk_anchor = _anchor_to_iso(
                        next((t.get("time_anchor") for t in chunk_turns if t.get("time_anchor")), None)
                    ) or session_anchor
                    documents.append(Document(
                        id=f"{conv_id}_s{s_idx}_{doc_idx}",
                        content=self._format_chat([chunk_turns]),
                        messages=chunk_turns,
                        user_id=conv_id,
                        timestamp=chunk_anchor,
                        context=f"{base_context} (session {s_idx + 1}/{len(sessions)})",
                    ))
                    doc_idx += 1
                    chunk_start = chunk_end

        if limit and ids is None:
            documents = documents[:limit]
        return documents
