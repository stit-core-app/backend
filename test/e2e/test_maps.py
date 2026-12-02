"""Карты КПО из учебного форка: подключить проект, загрузить карты из файлов, прочитать и править.

Копия учебного форка лежит в томе стека e2e как /projects/strategy (test/stack/compose.service.yml):
сервис пишет в неё файлы карт; загрузку и итог правки проверяет утилита слоя образа.
"""

import uuid
from datetime import datetime

import pytest

from client.http import Api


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
def test_connect_load_read_maps(admin: Api) -> None:
    project = admin.expect(
        "POST",
        "/api/projects",
        json={"org": "e2e-clinic", "name": "Клиника", "strategy": "/projects/strategy"},
        expected=200,
    ).json()["data"]
    pid = project["id"]

    first = admin.expect("POST", f"/api/projects/{pid}/load", expected=200).json()["data"]
    assert [m["map"] for m in first["maps"]] == ["clinic"]
    assert first["maps"][0]["outcome"] in {"loaded", "in-base"}

    again = admin.expect("POST", f"/api/projects/{pid}/load", expected=200).json()["data"]
    assert again["maps"] == [{"map": "clinic", "outcome": "in-base", "findings": []}]

    maps = admin.expect("GET", f"/api/projects/{pid}/maps", expected=200).json()["data"]
    assert [m["map"] for m in maps] == ["clinic"]
    clinic = maps[0]
    assert clinic["ref"] == "xpm:map:clinic"
    assert clinic["folder"]["loaded"]["by"] == "агент"
    assert clinic["modality"] == "как есть"

    one = admin.expect("GET", f"/api/projects/{pid}/maps/clinic", expected=200).json()["data"]
    assert one["name"] == clinic["name"]
    assert one["version"] == clinic["version"]
    assert one["content"]["map"]["modality"] == clinic["modality"]
    assert "xpm: 4" in one["source"]
    assert one["order"]["nodes"]
    assert admin.status("GET", f"/api/projects/{pid}/maps/absent") == 404


@pytest.mark.e2e
def test_edit_map(admin: Api) -> None:
    pid = clinic_project(admin)
    admin.expect("POST", f"/api/projects/{pid}/load", expected=200)
    path = f"/api/projects/{pid}/maps/clinic"
    view = admin.expect("GET", path, expected=200).json()["data"]
    change = {
        "action": "add",
        "target": {"ref": "xpm:point:clinic"},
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
    assert item["ref"] == f"xpm:point:clinic/{item['after']['id']}"

    again = admin.expect("POST", f"{path}/changes", json=change, expected=200).json()["data"]
    assert again == done

    stale = {**change, "request_id": str(uuid.uuid4())}
    refused = admin.expect("POST", f"{path}/changes", json=stale, expected=409).json()
    assert refused["code"] == "EXCHANGE_STALE_VERSION"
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


@pytest.mark.e2e
def test_overwrite_map(admin: Api) -> None:
    pid = clinic_project(admin)
    admin.expect("POST", f"/api/projects/{pid}/load", expected=200)
    path = f"/api/projects/{pid}/maps/clinic/overwrite"

    shown = admin.expect("POST", path, json={"mode": "preview"}, expected=200).json()["data"]
    assert shown["written"] is False
    states = {f["name"]: f["state"] for f in shown["files"]}
    assert states["docs/xpm/clinic/map.yaml"] == "same", "the files are the ones of the base"
    seen = [{"name": f["name"], "sha256": f["sha256"]} for f in shown["files"]]

    stale = {"mode": "confirm", "seen_files": seen[:1]}
    refused = admin.expect("POST", path, json=stale, expected=409).json()
    assert refused["code"] == "EXCHANGE_OVERWRITE_PREVIEW_STALE"
    confirm = {"mode": "confirm", "seen_files": seen}
    done = admin.expect("POST", path, json=confirm, expected=200).json()["data"]
    assert done["written"] is True
    view = admin.expect("GET", f"/api/projects/{pid}/maps/clinic", expected=200).json()["data"]
    assert view["folder"]["sync"] == "ok"
    assert view["folder"]["written_at"]


@pytest.mark.e2e
def test_load_map_folder(admin: Api) -> None:
    pid = clinic_project(admin)
    admin.expect("POST", f"/api/projects/{pid}/load", expected=200)
    view = f"/api/projects/{pid}/maps/clinic"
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
