"""E2E showcase: PATCH своего имени → outbox-строка user.events.updated → дрен →
core-NATS доставка. Полный async-путь через инфру; в payload — только ID и время.
"""

from collections.abc import Callable

import pytest

from client.http import Api
from client.models import UserUpdateRequest
from conftest import SeededUser
from infra import outbox
from infra.nats import NatsCollector
from infra.pg import Pg
from scenarios.auth import login

USER_UPDATED = "user.events.updated"


@pytest.mark.smoke
@pytest.mark.e2e
def test_update_event_flow(
    api: Api,
    user: SeededUser,
    pg: Pg,
    nats_collector: Callable[[list[str]], NatsCollector],
) -> None:
    login(api, user.email, user.password)
    me = api.me()

    # Подписка ДО PATCH — core NATS без реплея.
    with nats_collector([USER_UPDATED]) as nc:
        api.update_user(me.id, UserUpdateRequest(name="EvFlow", version=me.version))

        # 1. outbox: строка user.events.updated (детерминированно), затем дрен
        row = outbox.wait_for(pg, USER_UPDATED, predicate=lambda p: p.get("ID") == me.id)
        assert set(row["payload"]) == {"ID", "At"}, "в payload только ID и время"
        outbox.wait_for(
            pg,
            USER_UPDATED,
            predicate=lambda p: p.get("ID") == me.id,
            published=True,
        )

        # 2. core-NATS: реальная доставка user.events.updated
        nc.wait_for(USER_UPDATED, predicate=lambda p: p.get("ID") == me.id, timeout=10)
