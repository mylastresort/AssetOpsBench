import json

import mcp.types as types

from servers.thingsboard.main import _normalize_arguments, _summarize_devices


def test_normalize_arguments_drops_nulls_and_encodes_json_params():
    result = _normalize_arguments(
        {
            "deviceTypeFilterJson": {"type": "deviceType", "deviceType": "sensor"},
            "keyFiltersJson": None,
            "page": "0",
        }
    )

    assert result == {
        "deviceTypeFilterJson": '{"type": "deviceType", "deviceType": "sensor"}',
        "page": "0",
    }


def test_summarize_devices_returns_compact_device_listing():
    raw = {
        "data": [
            {
                "id": {"entityType": "DEVICE", "id": "abc"},
                "name": "Sensor A",
                "type": "temperature",
                "label": "Line 1",
                "large": {"ignored": True},
            }
        ],
        "totalElements": 1,
        "hasNext": False,
    }

    result = _summarize_devices(
        [types.TextContent(type="text", text=json.dumps(raw))]
    )

    payload = json.loads(result[0].text)
    assert payload == {
        "total_devices": 1,
        "returned_devices": 1,
        "has_next": False,
        "message": (
            "Found 1 ThingsBoard sensor/device records across 1 device types."
        ),
        "device_types": ["temperature"],
        "device_names": ["Sensor A"],
        "devices_by_type": {"temperature": ["Sensor A"]},
        "devices": [
            {
                "id": "abc",
                "name": "Sensor A",
                "type": "temperature",
                "label": "Line 1",
            }
        ],
    }
