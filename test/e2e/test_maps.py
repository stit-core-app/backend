"""Карты КПО из учебного форка: подключить проект, загрузить карты из файлов, прочитать и править.

Копия учебного форка лежит в томе стека e2e как /projects/strategy (test/stack/compose.service.yml):
сервис пишет в неё файлы карт; загрузку и итог правки проверяет утилита слоя образа.
"""

import hashlib
import json
import re
import subprocess
import uuid
from datetime import UTC, datetime
from pathlib import Path
from typing import Any
from urllib.parse import urlencode

import pytest

from client.http import Api

# MAP — карта учебного форка: «Запись к врачу» из примера клиники шаблона стратегии.
MAP = "zapis-k-vrachu"


def clinic_project(admin: Api) -> str:
    """ID проекта учебного форка: у форка один проект — его подключил соседний тест или этот."""
    found = admin.expect("GET", "/api/projects?org=e2e-clinic", expected=200).json()["data"]
    if found:
        return str(found[0]["id"])
    created = admin.expect(
        "POST",
        "/api/projects",
        json={"org": "e2e-clinic", "name": "Клиника", "strategy": "/projects/strategy"},
        expected=200,
    ).json()["data"]
    return str(created["id"])


@pytest.mark.e2e
def test_project_card(admin: Api) -> None:
    """Карточка проекта в перечне: описание от агента, карты в работе, неразобранные правки."""
    pid = clinic_project(admin)
    admin.expect("POST", f"/api/projects/{pid}/load", expected=200)
    body = {"org": "e2e-clinic", "name": "Клиника", "strategy": "/projects/strategy"}

    described = admin.expect(
        "POST", "/api/projects", json={**body, "description": "Запись к врачу"}, expected=200
    ).json()["data"]
    assert described["id"] == pid
    assert described["description"] == "Запись к врачу"
    again = admin.expect("POST", "/api/projects", json=body, expected=200).json()["data"]
    assert again["description"] == "Запись к врачу", "без описания прежнее остаётся"

    card = admin.expect("GET", "/api/projects?org=e2e-clinic", expected=200).json()["data"][0]
    assert card["description"] == "Запись к врачу"
    assert card["maps"] >= 1
    assert isinstance(card["pending"], int)
    assert admin.status("POST", "/api/projects", json={**body, "description": "я" * 161}) == 422


@pytest.mark.e2e
def test_connect_load_read_maps(admin: Api) -> None:
    project = admin.expect(
        "POST",
        "/api/projects",
        json={"org": "e2e-clinic", "name": "Клиника", "strategy": "/projects/strategy"},
        expected=200,
    ).json()["data"]
    pid = project["id"]

    first = admin.expect("POST", f"/api/projects/{pid}/load", expected=200).json()["data"]
    assert [m["map"] for m in first["maps"]] == ["zapis-k-vrachu"]
    assert first["maps"][0]["outcome"] in {"loaded", "in-base"}

    again = admin.expect("POST", f"/api/projects/{pid}/load", expected=200).json()["data"]
    assert again["maps"] == [{"map": "zapis-k-vrachu", "outcome": "in-base", "findings": []}]

    maps = admin.expect("GET", f"/api/projects/{pid}/maps", expected=200).json()["data"]
    assert [m["map"] for m in maps] == ["zapis-k-vrachu"]
    clinic = maps[0]
    assert clinic["ref"] == "xpm:map:zapis-k-vrachu"
    assert clinic["folder"]["loaded"]["by"] == "агент"
    assert clinic["folder"]["files_write"] == "open", "the service writes into the fork volume"
    assert clinic["modality"] == "как есть"

    one = admin.expect("GET", f"/api/projects/{pid}/maps/{MAP}", expected=200).json()["data"]
    assert one["name"] == clinic["name"]
    assert one["version"] == clinic["version"]
    assert one["content"]["map"]["modality"] == clinic["modality"]
    assert one["content"]["map"]["purpose"] == clinic["purpose"]
    assert one["folder"]["files_write"] == "open"
    assert "xpm: 4" in one["source"]
    [trigger] = [n for n in one["content"]["nodes"] if n["id"] == "Т3"]
    labels = [row.get("label") for row in trigger["table"]["rows"]]
    assert labels == ["Нет", "По ОМС", "Платно"], "the labels of the branches are in the content"
    assert one["order"]["nodes"]
    assert admin.status("GET", f"/api/projects/{pid}/maps/absent") == 404


@pytest.mark.e2e
def test_edit_map(admin: Api) -> None:
    pid = clinic_project(admin)
    admin.expect("POST", f"/api/projects/{pid}/load", expected=200)
    path = f"/api/projects/{pid}/maps/zapis-k-vrachu"
    view = admin.expect("GET", path, expected=200).json()["data"]
    change = {
        "action": "add",
        "target": {"ref": "xpm:point:zapis-k-vrachu"},
        "value": {"lane": "patient", "name": "Звонок пациента"},
        "expected_version": view["version"],
        "seen_load": view["folder"]["loaded"]["at"],
        "request_id": str(uuid.uuid4()),
    }

    done = admin.expect("POST", f"{path}/changes", json=change, expected=200).json()["data"]
    assert done["state"] is None
    assert done["version"] > view["version"]
    [item] = done["items"]
    assert item["op"] == "добавление"
    assert item["after"]["name"] == "Звонок пациента"
    assert item["ref"] == f"xpm:point:zapis-k-vrachu/{item['after']['id']}"

    again = admin.expect("POST", f"{path}/changes", json=change, expected=200).json()["data"]
    assert again == done

    blind = {
        **change,
        "expected_version": done["version"],
        "seen_load": None,
        "request_id": str(uuid.uuid4()),
    }
    refused = admin.expect("POST", f"{path}/changes", json=blind, expected=409).json()
    assert refused["code"] == "EXCHANGE_MAP_VIEW_STALE"

    edited = admin.expect("GET", path, expected=200).json()["data"]
    assert edited["version"] == done["version"]
    assert "Звонок пациента" in edited["source"]
    assert edited["folder"]["sync"] == "ok", "the files caught up with the base after the edit"
    assert edited["folder"]["written_at"]

    # Следующая правка сверяет диск с записанным: файлы на диске — те, что записал сервис.
    rename = {
        "action": "edit",
        "target": {"ref": item["ref"], "field": "name"},
        "value": "Звонок в клинику",
        "expected_version": done["version"],
        "seen_load": view["folder"]["loaded"]["at"],
        "request_id": str(uuid.uuid4()),
    }
    renamed = admin.expect("POST", f"{path}/changes", json=rename, expected=200).json()["data"]
    assert renamed["version"] == done["version"] + 1
    after = admin.expect("GET", path, expected=200).json()["data"]
    assert "Звонок в клинику" in after["source"]
    # Значение не того типа, что в схеме, правка не приводит молча: число в поле-строке — 422.
    number = {
        **rename,
        "value": 5,
        "expected_version": renamed["version"],
        "request_id": str(uuid.uuid4()),
    }
    refused = admin.expect("POST", f"{path}/changes", json=number, expected=422).json()
    assert refused["code"] == "EXCHANGE_INVALID_RESULT"
    assert after["folder"]["sync"] == "ok"
    written = [datetime.fromisoformat(f["written_at"]) for f in (edited["folder"], after["folder"])]
    assert written[1] >= written[0]

    # Правка с вида до переименования в том же поле — столкновение: карта не меняется до разбора.
    late = {**rename, "value": "Звонок врачу", "request_id": str(uuid.uuid4())}
    collided = admin.expect("POST", f"{path}/changes", json=late, expected=200).json()["data"]
    assert collided["state"] == "столкновение"
    assert collided["version"] == renamed["version"] + 1
    [seen] = collided["items"]
    assert (seen["after"], seen["current"]) == ("Звонок врачу", "Звонок в клинику")
    assert seen["change"]["n"] == renamed["n"]
    held = admin.expect("GET", path, expected=200).json()["data"]
    assert [c["n"] for c in held["pending"]] == [collided["n"]]
    assert "Звонок в клинику" in held["source"]
    decision = {
        "decision": "confirm",
        "seen_load": view["folder"]["loaded"]["at"],
        "request_id": str(uuid.uuid4()),
    }
    decided = admin.expect(
        "POST", f"{path}/changes/{collided['n']}/decision", json=decision, expected=200
    ).json()["data"]
    assert decided["decided"] == {"n": collided["n"], "state": "подтверждено"}
    assert decided["version"] == collided["version"] + 1
    final = admin.expect("GET", path, expected=200).json()["data"]
    assert "Звонок врачу" in final["source"]
    assert final["pending"] == []


@pytest.mark.e2e
def test_overwrite_map(admin: Api) -> None:
    pid = clinic_project(admin)
    admin.expect("POST", f"/api/projects/{pid}/load", expected=200)
    path = f"/api/projects/{pid}/maps/zapis-k-vrachu/overwrite"

    shown = admin.expect("POST", path, json={"mode": "preview"}, expected=200).json()["data"]
    assert shown["written"] is False
    states = {f["name"]: f["state"] for f in shown["files"]}
    assert states[f"docs/xpm/{MAP}/map.yaml"] == "same", "the files are the ones of the base"
    seen = [{"name": f["name"], "sha256": f["sha256"]} for f in shown["files"]]

    stale = {"mode": "confirm", "seen_files": seen[:1]}
    refused = admin.expect("POST", path, json=stale, expected=409).json()
    assert refused["code"] == "EXCHANGE_OVERWRITE_PREVIEW_STALE"
    confirm = {"mode": "confirm", "seen_files": seen}
    done = admin.expect("POST", path, json=confirm, expected=200).json()["data"]
    assert done["written"] is True
    view = admin.expect("GET", f"/api/projects/{pid}/maps/{MAP}", expected=200).json()["data"]
    assert view["folder"]["sync"] == "ok"
    assert view["folder"]["written_at"]


@pytest.mark.e2e
def test_map_files(admin: Api) -> None:
    pid = clinic_project(admin)
    admin.expect("POST", f"/api/projects/{pid}/load", expected=200)
    path = f"/api/projects/{pid}/maps/zapis-k-vrachu/files"

    tree = admin.expect("GET", path, expected=200).json()["data"]
    assert tree["root"] == "/projects/strategy"
    assert tree["files_write"] == "open"
    assert [g["id"] for g in tree["groups"]] == ["map", "prep"]
    files = {f["name"]: f for g in tree["groups"] for f in g["files"]}
    layer = files["map.yaml"]
    assert layer["path"] == "docs/xpm/zapis-k-vrachu/map.yaml"
    assert layer["writer"] == "app" and layer["state"] == "written"
    assert files["map.md"]["writer"] == "app-build"
    assert files["map.findings.yaml"] == {
        "name": "map.findings.yaml",
        "path": "docs/xpm/zapis-k-vrachu/map.findings.yaml",
        "role": "findings",
        "writer": "findings",
        "exists": False,
        "size": None,
        "modified_at": None,
        "state": "missing",
    }

    one = admin.expect("GET", f"{path}/map.yaml", expected=200).json()["data"]
    text = one["text"].encode()
    assert "xpm: 4" in one["text"]
    assert one["size"] == layer["size"] == len(text)
    assert one["sha256"] == hashlib.sha256(text).hexdigest()
    assert one["modified_at"] == layer["modified_at"]
    absent = admin.expect("GET", f"{path}/map.findings.yaml", expected=404).json()
    assert absent["code"] == "EXCHANGE_FILE_NOT_FOUND"
    unknown = admin.expect("GET", f"{path}/notes.yaml", expected=404).json()
    assert unknown["code"] == "EXCHANGE_FILE_NOT_FOUND"
    assert admin.status("GET", f"{path}/Map.YAML") == 422


@pytest.mark.e2e
def test_map_changes(admin: Api) -> None:
    pid = clinic_project(admin)
    admin.expect("POST", f"/api/projects/{pid}/load", expected=200)
    path = f"/api/projects/{pid}/maps/zapis-k-vrachu"
    view = admin.expect("GET", path, expected=200).json()["data"]
    change = {
        "action": "add",
        "target": {"ref": "xpm:point:zapis-k-vrachu"},
        "value": {"lane": "patient", "name": "Правка в листе"},
        "expected_version": view["version"],
        "seen_load": view["folder"]["loaded"]["at"],
        "request_id": str(uuid.uuid4()),
    }
    done = admin.expect("POST", f"{path}/changes", json=change, expected=200).json()["data"]
    [item] = done["items"]

    query = urlencode({"ref": item["ref"], "order": "desc"})
    listed = admin.expect("GET", f"{path}/changes?{query}", expected=200).json()
    data = listed["data"]
    summary = (data["map"], data["version"], data["counts"]["matched"])
    assert summary == ("zapis-k-vrachu", done["version"], 1)
    [own] = data["changes"]
    signed = admin.me().name
    assert (own["n"], own["by"], own["action"], own["state"]) == (done["n"], signed, "add", None)
    placed = ("current", "change")
    stored = [{k: v for k, v in it.items() if k not in placed} for it in done["items"]]
    assert own["items"] == stored, "the list keeps what the change wrote, the answer adds the place"
    assert own["decides"] == [] and "decided" not in own
    assert (listed["page"], listed["size"]) == (1, 20)

    newest = admin.expect("GET", f"{path}/changes?order=desc&size=1", expected=200).json()["data"]
    assert newest["counts"]["matched"] == done["version"], "without a filter every change matches"
    assert [c["n"] for c in newest["changes"]] == [done["version"]]
    pending = urlencode({"state": "допущение,столкновение"})
    unresolved = admin.expect("GET", f"{path}/changes?{pending}", expected=200).json()["data"]
    assert unresolved["counts"]["matched"] == unresolved["counts"]["pending"]
    refused = urlencode({"state": "черновик"})
    admin.expect("GET", f"{path}/changes?{refused}", expected=422)


@pytest.mark.e2e
def test_map_comments(admin: Api) -> None:
    pid = clinic_project(admin)
    admin.expect("POST", f"/api/projects/{pid}/load", expected=200)
    path = f"/api/projects/{pid}/maps/zapis-k-vrachu/comments"

    listed = admin.expect("GET", path, expected=200).json()["data"]
    assert listed["map"] == "zapis-k-vrachu"
    assert set(listed["counts"]) == {"open", "resolved"}
    assert len(listed["threads"]) <= listed["counts"]["open"] + listed["counts"]["resolved"]
    first = f"xpm:point:{MAP}/1"
    one = urlencode({"ref": first, "state": "открыт"})
    own = admin.expect("GET", f"{path}?{one}", expected=200).json()["data"]
    assert all(t["ref"] == first and t["state"] == "открыт" for t in own["threads"])
    assert own["counts"] == listed["counts"], "the counts are of the whole map"
    refused = urlencode({"state": "закрыт"})
    admin.expect("GET", f"{path}?{refused}", expected=422)
    assert admin.status("GET", f"/api/projects/{pid}/maps/absent/comments") == 404


@pytest.mark.e2e
def test_map_comment_writes(admin: Api) -> None:
    pid = clinic_project(admin)
    admin.expect("POST", f"/api/projects/{pid}/load", expected=200)
    path = f"/api/projects/{pid}/maps/zapis-k-vrachu"
    view = admin.expect("GET", path, expected=200).json()["data"]
    seen = view["folder"]["loaded"]["at"]
    post = {
        "ref": "xpm:point:zapis-k-vrachu/1",
        "field": "name",
        "text": "Кто звонит пациенту?",
        "seen_load": seen,
        "request_id": str(uuid.uuid4()),
    }

    posted = admin.expect("POST", f"{path}/comments", json=post, expected=200).json()["data"]
    assert posted["state"] == "открыт" and posted["replies"] == 0
    again = admin.expect("POST", f"{path}/comments", json=post, expected=200).json()["data"]
    assert again == posted
    n = posted["id"]
    reply = {"text": "Колл-центр", "seen_load": seen, "request_id": str(uuid.uuid4())}
    replied = admin.expect("POST", f"{path}/comments/{n}/posts", json=reply, expected=200)
    assert replied.json()["data"]["replies"] == 1
    resolve = {"state": "решён", "seen_load": seen}
    resolved = admin.expect("POST", f"{path}/comments/{n}/state", json=resolve, expected=200)
    assert resolved.json()["data"]["resolved"]["by"]
    twice = admin.expect("POST", f"{path}/comments/{n}/state", json=resolve, expected=409).json()
    assert twice["code"] == "COMMENT_ALREADY_RESOLVED"

    absent = {**post, "ref": "xpm:point:zapis-k-vrachu/zz", "request_id": str(uuid.uuid4())}
    refused = admin.expect("POST", f"{path}/comments", json=absent, expected=422).json()
    assert refused["code"] == "COMMENT_INVALID_POST"
    other = {**reply, "request_id": str(uuid.uuid4())}
    missing = admin.expect("POST", f"{path}/comments/999/posts", json=other, expected=404).json()
    assert missing["code"] == "COMMENT_NOT_FOUND"
    blind = {**post, "seen_load": None, "request_id": str(uuid.uuid4())}
    stale = admin.expect("POST", f"{path}/comments", json=blind, expected=409).json()
    assert stale["code"] == "EXCHANGE_MAP_VIEW_STALE"

    listed = admin.expect("GET", f"{path}/comments", expected=200).json()["data"]
    assert [t["id"] for t in listed["threads"] if t["state"] == "решён"] == [n]
    after = admin.expect("GET", path, expected=200).json()["data"]
    assert after["version"] == view["version"], "comments do not touch the journal"
    tree = admin.expect("GET", f"{path}/files", expected=200).json()["data"]
    files = {f["name"]: f for group in tree["groups"] for f in group["files"]}
    assert files["map.comments.yaml"]["writer"] == "app"
    assert files["map.comments.yaml"]["state"] == "written"
    one = admin.expect("GET", f"{path}/files/map.comments.yaml", expected=200).json()["data"]
    assert "Колл-центр" in one["text"] and "state: решён" in one["text"]
    assert after["comments"]["open"] == view["comments"]["open"], "the new thread is resolved"
    assert after["comments"]["changed_at"] != view["comments"]["changed_at"]

    gone = f"{path}/comments/{n}?{urlencode({'seen_load': seen})}"
    assert not admin.expect("DELETE", gone, expected=204).content
    left = admin.expect("GET", f"{path}/comments", expected=200).json()["data"]
    assert n not in [t["id"] for t in left["threads"]]
    assert admin.expect("DELETE", gone, expected=404).json()["code"] == "COMMENT_NOT_FOUND"
    undo = {"seen_load": seen}
    back = admin.expect("POST", f"{path}/comments/{n}/restore", json=undo, expected=200)
    assert back.json()["data"]["id"] == n and back.json()["data"]["replies"] == 1
    kept = admin.expect("GET", f"{path}/files/map.comments.yaml", expected=200).json()["data"]
    assert "Колл-центр" in kept["text"]


@pytest.mark.e2e
def test_load_map_folder(admin: Api) -> None:
    pid = clinic_project(admin)
    admin.expect("POST", f"/api/projects/{pid}/load", expected=200)
    view = f"/api/projects/{pid}/maps/zapis-k-vrachu"
    path = f"{view}/load"
    before = admin.expect("GET", view, expected=200).json()["data"]["folder"]

    shown = admin.expect("POST", path, json={"mode": "preview"}, expected=200).json()["data"]
    assert shown["case"] == "unchanged", "the files are the ones of the base"
    assert shown["losses"] == [] and shown["new"] == []
    seen = [{"name": f["name"], "sha256": f["sha256"]} for f in shown["files"]]

    refused = admin.expect("POST", path, json={"mode": "confirm"}, expected=409).json()
    assert refused["code"] == "EXCHANGE_LOAD_PREVIEW_STALE"
    confirm = {"mode": "confirm", "seen_files": seen}
    done = admin.expect("POST", path, json=confirm, expected=200).json()["data"]
    assert done["case"] == "unchanged"
    assert "loaded" not in done, "the same files load nothing"
    after = admin.expect("GET", view, expected=200).json()["data"]["folder"]
    assert after.get("loaded") == before.get("loaded")


@pytest.mark.e2e
def test_map_findings(admin: Api, agent: Api) -> None:
    pid = clinic_project(admin)
    admin.expect("POST", f"/api/projects/{pid}/load", expected=200)
    path = f"/api/projects/{pid}/maps/zapis-k-vrachu"
    seen = admin.expect("GET", path, expected=200).json()["data"]["folder"]["loaded"]["at"]
    point = {"code": "XPM-E01", "ref": "xpm:point:zapis-k-vrachu/1", "field": "name"}
    gone = {"code": "XPM-E02", "ref": "xpm:point:zapis-k-vrachu/999"}
    text = {
        "lens": "point-cut",
        "severity": "подсказка",
        "title": "Точка названа словами регистратуры",
        "risk": "Пациент не узнает свой шаг",
        "suggestion": "Спросить на встрече, как пациент называет этот шаг",
        "evidence": "map.yaml: узел 1",
    }
    run = {
        "lenses": ["point-cut"],
        "at": "2026-12-03T10:00:00+03:00",
        "seen_load": seen,
        "findings": [{**point, **text}, {**gone, **text}],
    }
    audit = f"{path}/findings/xpm-audit"
    assert admin.status("PUT", audit, json=run) == 403, "only an agent syncs audit findings"
    synced = agent.expect("PUT", audit, json=run, expected=200).json()["data"]
    assert (synced["added"], synced["report"]) == ([point], [gone])

    listed = admin.expect("GET", f"{path}/findings", expected=200).json()["data"]
    checks = [f for f in listed["findings"] if f["kind"] == "check"]
    assert listed["open"] == 1 + len(checks), "the open audit finding and the map check"
    assert listed["audits"] == [{"audit": "xpm-audit", "lens": "point-cut", "at": run["at"]}]
    [found] = [f for f in listed["findings"] if f["kind"] == "audit"]
    assert (found["code"], found["state"]) == ("XPM-E01", "открыта")
    tree = admin.expect("GET", f"{path}/files", expected=200).json()["data"]
    files = {f["name"]: f for g in tree["groups"] for f in g["files"]}
    assert files["map.findings.yaml"]["exists"], "the run is in the findings file of the map"

    answer = {**point, "answer": "принята", "seen_load": seen}
    answers = f"{path}/findings/answer"
    refused = admin.expect("POST", answers, json=answer, expected=422).json()
    assert refused["code"] == "FINDING_WHY_REQUIRED"
    answer["why"] = "Так говорит регистратура"
    answered = admin.expect("POST", answers, json=answer, expected=200).json()["data"]
    decided = answered["decided"]
    assert (answered["state"], decided["why"]) == ("принята", answer["why"])

    again = agent.expect("PUT", audit, json=run, expected=200).json()["data"]
    kept = [k["code"] for k in again["kept"]]
    assert kept == ["XPM-E01"], "the run does not reopen an accepted finding"
    after = admin.expect("GET", f"{path}/findings", expected=200).json()["data"]
    waiting = [f for f in after["findings"] if f["state"] == "открыта"]
    assert after["open"] == len(waiting)
    assert all(f["kind"] == "check" for f in waiting), "only the findings of the map check wait"


@pytest.mark.e2e
def test_map_check(admin: Api) -> None:
    """После находок аудита: список проверяет файлы карты утилитой слоя и запоминает итог — время
    и счётчик записей. Находку проверки учебной карты по правилу с признаком act закрывает
    действие, ответ на неё — 409; по правилу без признака — ответ."""
    pid = clinic_project(admin)
    path = f"/api/projects/{pid}/maps/zapis-k-vrachu"
    seen = admin.expect("GET", path, expected=200).json()["data"]["folder"]["loaded"]["at"]
    listed = admin.expect("GET", f"{path}/findings", expected=200).json()["data"]
    check = listed["check"]
    assert check["revision"] >= 0 and check["checked_at"]
    machine = [f for f in listed["findings"] if f["kind"] == "check"]
    closing = {f["code"]: f["closing"] for f in machine}
    assert {"XPM-C06": "act", "XPM-L03": "act", "XPM-F14": "answer"}.items() <= closing.items()
    assert all((f["audit"], f["lens"]) == ("xpm.py", "check") for f in machine)
    assert all(f["state"] == "открыта" and "risk" not in f for f in machine)

    barrier = next(f for f in machine if f["code"] == "XPM-C06")
    answer = {"code": barrier["code"], "ref": barrier["ref"], "answer": "принята", "why": "Так"}
    answer["seen_load"] = seen
    if "field" in barrier:
        answer["field"] = barrier["field"]
    refused = admin.expect("POST", f"{path}/findings/answer", json=answer, expected=409).json()
    assert refused["code"] == "FINDING_ANSWER_NOT_ALLOWED"
    again = admin.expect("GET", f"{path}/findings", expected=200).json()["data"]
    assert again["check"] == check, "no writes since: the kept check"


@pytest.mark.e2e
def test_create_map(admin: Api) -> None:
    """В конце файла: новые карты ложатся в том форка, а перечень карт форка в начале файла —
    ровно zapis-k-vrachu."""
    pid = clinic_project(admin)
    admin.expect("POST", f"/api/projects/{pid}/load", expected=200)
    maps = f"/api/projects/{pid}/maps"
    body = {
        "name": "Запись к врачу онлайн",
        "modality": "как будет",
        "purpose": "Убрать звонки",
        "boundary": {"start": "Пациент решил записаться", "end": "Запись подтверждена"},
        "request_id": str(uuid.uuid4()),
    }

    card = admin.expect("POST", maps, json=body, expected=200).json()["data"]
    assert card["map"] == "zapis-k-vrachu-onlayn"
    assert card["ref"] == "xpm:map:zapis-k-vrachu-onlayn"
    assert (card["status"], card["version"], card["modality"]) == ("draft", 1, "как будет")
    assert card["purpose"] == "Убрать звонки"
    assert card["folder"]["access"] == "editable"
    assert card["last_change"]["by"]
    again = admin.expect("POST", maps, json=body, expected=200).json()["data"]
    assert again["map"] == card["map"] and again["version"] == 1, "the same request is the same map"
    other = {**body, "name": "Отгрузка"}
    refused = admin.expect("POST", maps, json=other, expected=422).json()
    assert refused["code"] == "EXCHANGE_REQUEST_ID_REUSED"
    twin = {**body, "request_id": str(uuid.uuid4())}
    second = admin.expect("POST", maps, json=twin, expected=200).json()["data"]
    assert second["map"] == "zapis-k-vrachu-onlayn-2", "a taken address gets a suffix"
    blank = {**body, "name": "«!»", "request_id": str(uuid.uuid4())}
    invalid = admin.expect("POST", maps, json=blank, expected=422).json()
    assert invalid["code"] == "EXCHANGE_INVALID_MAP"

    path = f"{maps}/{card['map']}"
    view = admin.expect("GET", path, expected=200).json()["data"]
    assert view["content"]["map"]["boundary"] == body["boundary"]
    actor = {"id": "potrebitel", "name": "Потребитель", "kind": "актор"}
    assert view["content"]["lanes"] == [actor], "the first lane is the default actor"
    assert view["content"]["nodes"] == []
    assert view["folder"]["sync"] == "ok", "the files of the new map follow the base"
    assert "loaded" not in view["folder"]
    [first] = admin.expect("GET", f"{path}/changes", expected=200).json()["data"]["changes"]
    assert (first["n"], first["action"], first["by"]) == (1, "add", card["last_change"]["by"])
    files = admin.expect("GET", f"{path}/files", expected=200).json()["data"]
    states = {f["name"]: f["state"] for g in files["groups"] for f in g["files"]}
    assert states["map.yaml"] == states["map.changes.yaml"] == "written"

    point = {
        "action": "add",
        "target": {"ref": f"xpm:point:{card['map']}"},
        "value": {"lane": "potrebitel", "name": "Решил записаться"},
        "expected_version": 1,
        "seen_load": None,
        "request_id": str(uuid.uuid4()),
    }
    done = admin.expect("POST", f"{path}/changes", json=point, expected=200).json()["data"]
    assert done["version"] == 2, "the first change explains the map: no pull before the edit"


@pytest.mark.e2e
def test_archive_project(admin: Api) -> None:
    """После новой карты: проект в архиве только читают — комментарий и новая карта отвечают 409,
    карта читается, вкладки перечня считают проекты; из архива проект возвращается в работу."""
    pid = clinic_project(admin)
    admin.expect("POST", f"/api/projects/{pid}/load", expected=200)
    path = f"/api/projects/{pid}/maps/zapis-k-vrachu"
    seen = admin.expect("GET", path, expected=200).json()["data"]["folder"]["loaded"]["at"]
    state = f"/api/projects/{pid}/state"

    card = admin.expect("POST", state, json={"state": "archived"}, expected=200).json()["data"]
    assert (card["id"], card["state"]) == (pid, "archived")
    again = admin.expect("POST", state, json={"state": "archived"}, expected=200).json()["data"]
    assert again == card, "the same state writes nothing"
    archived = admin.expect("GET", "/api/projects?state=archived", expected=200).json()
    assert pid in [p["id"] for p in archived["data"]]
    assert archived["total"] == archived["counts"]["archived"] == len(archived["data"])
    active = admin.expect("GET", "/api/projects?state=active", expected=200).json()
    assert pid not in [p["id"] for p in active["data"]]
    assert active["counts"] == archived["counts"]

    post = {
        "ref": "xpm:point:zapis-k-vrachu/1",
        "field": "name",
        "text": "Кто звонит пациенту?",
        "seen_load": seen,
        "request_id": str(uuid.uuid4()),
    }
    refused = admin.expect("POST", f"{path}/comments", json=post, expected=409).json()
    assert refused["code"] == "EXCHANGE_PROJECT_ARCHIVED"
    new_map = {"name": "Отгрузка", "modality": "как есть", "request_id": str(uuid.uuid4())}
    maps = f"/api/projects/{pid}/maps"
    refused = admin.expect("POST", maps, json=new_map, expected=409).json()
    assert refused["code"] == "EXCHANGE_PROJECT_ARCHIVED"
    assert admin.expect("GET", path, expected=200).json()["data"]["content"]["lanes"]

    back = admin.expect("POST", state, json={"state": "active"}, expected=200).json()["data"]
    assert back["state"] == "active"
    posted = admin.expect("POST", f"{path}/comments", json=post, expected=200).json()["data"]
    assert posted["state"] == "открыт", "the project takes writes again"


def fork_write(rel: str, text: str) -> None:
    """Файл учебного форка в томе стека — так агент пишет файлы карты мимо кабинета."""
    root = Path(__file__).resolve().parents[2]
    done = subprocess.run(
        ["bash", "test/stack/fork.sh", rel],
        input=text,
        text=True,
        capture_output=True,
        check=False,
        cwd=root,
    )
    assert done.returncode == 0, done.stderr


def agent_rename(admin: Api, path: str, name: str) -> int:
    """Допущение агента: в файлах карты он переименовал точку 1 правкой со статусом «допущение»,
    кабинет загрузил файлы; номер правки."""
    view = admin.expect("GET", path, expected=200).json()["data"]
    [point] = [n for n in view["content"]["nodes"] if n["id"] == "1"]
    files = f"{path}/files"
    source = admin.expect("GET", f"{files}/map.yaml", expected=200).json()["data"]["text"]
    changes = admin.expect("GET", f"{files}/map.changes.yaml", expected=200).json()["data"]["text"]
    line = f"name: {point['name']}\n"
    assert source.count(line) == 1, "the name of point 1 is a plain line of the map"
    found = re.search(r"^( *)- n: ", changes, re.M)
    assert found, "the changes file lists changes"
    n = int(view["version"]) + 1
    at = datetime.now(UTC).strftime("%Y-%m-%dT%H:%M:%SZ")
    entry = [
        f"- n: {n}",
        f'  at: "{at}"',
        "  by: агент",
        "  action: edit",
        "  items:",
        "    - ref: xpm:point:zapis-k-vrachu/1",
        "      field: name",
        "      op: изменение",
        f"      before: {json.dumps(point['name'], ensure_ascii=False)}",
        f"      after: {json.dumps(name, ensure_ascii=False)}",
        "  state: допущение",
    ]
    tail = "".join(found.group(1) + e + "\n" for e in entry)
    fork_write("docs/xpm/zapis-k-vrachu/map.changes.yaml", changes + tail)
    fork_write("docs/xpm/zapis-k-vrachu/map.yaml", source.replace(line, f"name: {name}\n"))
    load = f"{path}/load"
    shown = admin.expect("POST", load, json={"mode": "preview"}, expected=200).json()["data"]
    seen = [{"name": f["name"], "sha256": f["sha256"]} for f in shown["files"]]
    admin.expect("POST", load, json={"mode": "confirm", "seen_files": seen}, expected=200)
    return n


@pytest.mark.e2e
def test_decide_assumption(admin: Api) -> None:
    """Допущение агента из файлов разбирает человек: confirm оставляет значение агента, reject
    возвращает прежнее обратной правкой; повтор ключа — тот же разбор."""
    pid = clinic_project(admin)
    admin.expect("POST", f"/api/projects/{pid}/load", expected=200)
    path = f"/api/projects/{pid}/maps/zapis-k-vrachu"

    n = agent_rename(admin, path, "Записаться онлайн")
    view = admin.expect("GET", path, expected=200).json()["data"]
    assert [(c["n"], c["state"]) for c in view["pending"]] == [(n, "допущение")]
    assert "Записаться онлайн" in view["source"], "a pending change of the agent stands on the map"
    seen = view["folder"]["loaded"]["at"]
    confirm = {"decision": "confirm", "seen_load": seen, "request_id": str(uuid.uuid4())}
    decision = f"{path}/changes/{n}/decision"
    confirmed = admin.expect("POST", decision, json=confirm, expected=200).json()["data"]
    assert confirmed["decided"] == {"n": n, "state": "подтверждено"}
    assert [it["after"] for it in confirmed["items"]] == ["Записаться онлайн"], "the trace of it"
    kept = admin.expect("GET", path, expected=200).json()["data"]
    assert kept["pending"] == [] and "Записаться онлайн" in kept["source"]

    n = agent_rename(admin, path, "Записаться по телефону")
    seen = admin.expect("GET", path, expected=200).json()["data"]["folder"]["loaded"]["at"]
    reject = {"decision": "reject", "seen_load": seen, "request_id": str(uuid.uuid4())}
    decision = f"{path}/changes/{n}/decision"
    rejected = admin.expect("POST", decision, json=reject, expected=200).json()["data"]
    assert rejected["decided"] == {"n": n, "state": "отклонено"}
    [back] = rejected["items"]
    assert (back["before"], back["after"]) == ("Записаться по телефону", "Записаться онлайн")
    again = admin.expect("POST", decision, json=reject, expected=200).json()["data"]
    assert again == rejected, "the same key is the same decision"
    final = admin.expect("GET", path, expected=200).json()["data"]
    assert final["pending"] == [] and "Записаться онлайн" in final["source"]
    assert "Записаться по телефону" not in final["source"]


@pytest.mark.e2e
def test_undo_decision(admin: Api) -> None:
    """Отмена своего ответа на допущение агента: допущение снова неразобранное, карта — с его
    значением, и его разбирают заново; confirm, который карту не менял, отменяется следом;
    отмену ответа не отменяют."""
    pid = clinic_project(admin)
    admin.expect("POST", f"/api/projects/{pid}/load", expected=200)
    path = f"/api/projects/{pid}/maps/zapis-k-vrachu"

    def decide(n: int, decision: str) -> int:
        seen = admin.expect("GET", path, expected=200).json()["data"]["folder"]["loaded"]["at"]
        body = {"decision": decision, "seen_load": seen, "request_id": str(uuid.uuid4())}
        done = admin.expect("POST", f"{path}/changes/{n}/decision", json=body, expected=200)
        return int(done.json()["data"]["n"])

    def undo(n: int, expected: int) -> Any:
        view = admin.expect("GET", path, expected=200).json()["data"]
        body = {
            "action": "undo",
            "target": {"ref": "xpm:map:zapis-k-vrachu"},
            "value": n,
            "expected_version": view["version"],
            "seen_load": view["folder"]["loaded"]["at"],
            "request_id": str(uuid.uuid4()),
        }
        return admin.expect("POST", f"{path}/changes", json=body, expected=expected).json()

    n = agent_rename(admin, path, "Записаться через приложение")
    undone = undo(decide(n, "confirm"), 200)["data"]
    assert [it["after"] for it in undone["items"]] == ["Записаться через приложение"], "a trace"
    view = admin.expect("GET", path, expected=200).json()["data"]
    assert [(c["n"], c["state"]) for c in view["pending"]] == [(n, "допущение")]
    assert "Записаться через приложение" in view["source"]
    refused = undo(int(undone["n"]), 409)
    assert refused["code"] == "EXCHANGE_UNDO_UNAVAILABLE"

    rejected = decide(n, "reject")
    source = admin.expect("GET", path, expected=200).json()["data"]["source"]
    assert "Записаться через приложение" not in source
    [back] = undo(rejected, 200)["data"]["items"]
    assert back["after"] == "Записаться через приложение", "the value of the agent is back"
    final = admin.expect("GET", path, expected=200).json()["data"]
    assert [(c["n"], c["state"]) for c in final["pending"]] == [(n, "допущение")]
    assert "Записаться через приложение" in final["source"]
    assert final["folder"]["sync"] == "ok", "the files caught up with the base"
    decide(n, "confirm")
    decided = admin.expect("GET", path, expected=200).json()["data"]
    assert decided["pending"] == [], "the reopened assumption is decided again"
