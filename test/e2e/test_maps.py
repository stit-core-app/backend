"""Карты КПО из учебного форка: подключить проект, загрузить карты из файлов, прочитать по API.

Учебный форк смонтирован в стек e2e как /projects/strategy (test/stack/compose.service.yml),
загрузка проверяет карту утилитой слоя образа.
"""

import pytest

from client.http import Api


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

    one = admin.expect("GET", f"/api/projects/{pid}/maps/clinic", expected=200).json()["data"]
    assert one["name"] == clinic["name"]
    assert one["version"] == clinic["version"]
    assert "xpm: 4" in one["source"]
    assert one["order"]["nodes"]
    assert admin.status("GET", f"/api/projects/{pid}/maps/absent") == 404
