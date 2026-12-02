"""Authz-матрица ручек user-домена (internal/domain/user/policy.go): CanChangeStatus = admin-only;
CanGetByID/CanUpdate = selfOrAdmin. Списка и удаления пользователей в API нет.
"""

import pytest

from client.http import Api
from conftest import SeededUser
from infra.pg import Pg
from scenarios.auth import login


@pytest.mark.smoke
@pytest.mark.e2e
def test_no_user_list(api: Api, user: SeededUser, admin: Api) -> None:
    login(api, user.email, user.password)
    # списка пользователей нет ни у кого, и у admin тоже
    assert api.status("GET", "/api/users") in (404, 405)
    assert admin.status("GET", "/api/users") in (404, 405)


@pytest.mark.smoke
@pytest.mark.e2e
def test_get_by_id_self_or_admin(
    api: Api, user: SeededUser, other_user: SeededUser, admin: Api, pg: Pg
) -> None:
    login(api, user.email, user.password)
    me = api.me()
    other_row = pg.users_row(other_user.email)
    assert other_row is not None
    other_id = str(other_row["id"])

    assert api.status("GET", f"/api/users/{me.id}") == 200      # свой → 200
    assert api.status("GET", f"/api/users/{other_id}") == 403   # чужой → 403
    assert admin.status("GET", f"/api/users/{me.id}") == 200     # admin любой
    assert admin.status("GET", f"/api/users/{other_id}") == 200


@pytest.mark.smoke
@pytest.mark.e2e
def test_update_cross_user_forbidden_no_delete(
    api: Api, user: SeededUser, other_user: SeededUser, admin: Api, pg: Pg
) -> None:
    login(api, user.email, user.password)
    other_row = pg.users_row(other_user.email)
    assert other_row is not None
    other_id = str(other_row["id"])

    assert (
        api.status(
            "PATCH",
            f"/api/users/{other_id}",
            json={"name": "hijacked", "version": 1},
        )
        == 403
    )
    # удаления пользователя в API нет: ни своим входом, ни входом admin
    assert api.status("DELETE", f"/api/users/{other_id}") in (404, 405)
    assert admin.status("DELETE", f"/api/users/{other_id}") in (404, 405)

    # целевая строка не изменилась
    after = pg.users_row(other_user.email)
    assert after is not None
    assert after["name"] == "Other User"
    assert after["status"] == "active"
