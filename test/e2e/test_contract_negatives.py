"""Тонкие негативы: регистрации нет (404), 404 по id, 401-без-cookie."""

import uuid

import pytest

from client.http import Api


@pytest.mark.e2e
def test_no_registration_404(api: Api) -> None:
    # Учётную запись заводит только seed-admin: операции регистрации у сервиса нет.
    assert api.status(
        "POST", "/api/auth/register",
        json={"email": "new@example.com", "password": "e2e-pass-12345", "name": "New"},
    ) == 404


@pytest.mark.e2e
def test_get_unknown_user_404(admin: Api) -> None:
    assert admin.status("GET", f"/api/users/{uuid.uuid4()}") == 404


@pytest.mark.e2e
def test_protected_without_cookie_401(api: Api) -> None:
    assert api.status("GET", "/api/users/me") == 401
    assert api.status("GET", "/api/projects") == 401
