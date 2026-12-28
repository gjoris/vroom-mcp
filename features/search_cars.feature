@search_cars
Feature: Searching cars
  As someone looking for a used electric car near home
  I want to filter vroom.be listings by make, price, age, mileage and distance
  So that I only see cars from dealers I can visit

  Scenario: Electric cars from dealers within 30 km of Lier, nearest first
    When I call "search_cars" with:
      """
      {"fuel": "elektrisch", "postcode": "2500", "radius_km": 30}
      """
    Then the call succeeds
    And the car ids are "1001,1005,1002,1008"
    And "total" is "4"
    And "site_total" is "7"
    And "scanned" is "7"
    And "excluded_without_address" is "1"
    And "origin.place" is "Lier"
    And "cars.0.distance_km" is "0"
    And "cars.1.distance_km" is "12.3"
    And "cars.0.dealer.name" is "Garage Noord"
    And "cars.0.dealer.street" is "Hoogveldweg 91"
    And "cars.0.dealer.phone" is "+3230000000"
    And "cars.0.seller_type" is "dealer"
    And "cars.0.price_eur" is "29990"
    And "cars.0.previous_price_eur" is "31990"
    And "cars.0.mileage_km" is "12500"
    And "cars.0.first_registration" is "2025-03-01"
    And "cars.0.title" is "Kia EV3 Earth 81,4 kWh"
    And "cars.0.url" is "https://www.vroom.be/nl/tweedehands-autos/kia-ev3-earth-81-kwh-1001"
    And "cars.0.dedup.key" is "kia|ev3|2025-03|12500|29990|2500"
    And "cars.0.dedup.carpass_id" is "00001001-1111-4111-8111-111111111111"
    And "cars.3.dealer.phone" is absent
    And "cars.3.power_kw" is "110"
    And "cars.3.previous_price_eur" is "15990"
    And "notes" contains "straight line"
    And "notes" contains "no showroom address"
    And the site was asked for "/nl/aanbod/__data.json?fuel_type=2&page=1&per_page=100"

  Scenario: Without a radius every car gets a distance when its dealer has an address
    When I call "search_cars" with:
      """
      {"fuel": "electric", "postcode": "2500", "limit": 10}
      """
    Then the call succeeds
    And "total" is "6"
    And "cars.4.dealer.name" is "Gent Cars"
    And "cars.5.dealer.name" is "Autohero"
    And "cars.5.dealer.located" is "false"
    And "cars.5.distance_km" is absent

  Scenario: Make and model are matched on the site's brand page and locally
    When I call "search_cars" with:
      """
      {"make": "skoda", "model": "enyaq"}
      """
    Then the call succeeds
    And the car ids are "1005"
    And "cars.0.condition" is "new"
    And "cars.0.first_registration" is absent
    And the site was asked for "/nl/aanbod/__data.json?per_page=1"
    And the site was asked for "/nl/aanbod/skoda/__data.json?page=1&per_page=100"

  Scenario Outline: Common spellings of a make resolve to the site's brand page
    When I call "search_cars" with:
      """
      {"make": "<make>"}
      """
    Then the call succeeds
    And the site was asked for "/nl/aanbod/<slug>/__data.json?page=1&per_page=100"

    Examples:
      | make          | slug           |
      | Mercedes-Benz | mercedes       |
      | mercedes benz | mercedes       |
      | Lynk & Co     | lynkandco      |
      | lynk&co       | lynkandco      |
      | VW            | volkswagen     |
      | DS            | ds-automobiles |
      | Citroen       | citroen        |
      | SKODA         | skoda          |

  Scenario: An unknown make suggests close matches
    When I call "search_cars" with:
      """
      {"make": "Merc"}
      """
    Then the call fails with "did you mean Mercedes"

  Scenario: A model can also match the version text
    When I call "search_cars" with:
      """
      {"make": "Volkswagen", "model": "pro 58"}
      """
    Then the call succeeds
    And the car ids are "1002"
    And "cars.0.programme" is "My Way"

  Scenario: Price, mileage and condition are filtered by the site, the year locally
    When I call "search_cars" with:
      """
      {"price_min": 15000, "price_max": 30000, "km_min": 1000, "km_max": 50000, "condition": "used", "year_min": 2022, "year_max": 2024, "sort": "km"}
      """
    Then the call succeeds
    And the car ids are "1004,1002"
    And the site was asked for "/nl/aanbod/__data.json?budget_max=30000&budget_min=15000&mileage_max=50000&mileage_min=1000&page=1&per_page=100&vehicle_status=2"

  Scenario: New cars without a registration date pass a minimum year
    When I call "search_cars" with:
      """
      {"make": "skoda", "year_min": 2024}
      """
    Then the call succeeds
    And the car ids are "1005"

  Scenario: New cars only
    When I call "search_cars" with:
      """
      {"condition": "nieuw"}
      """
    Then the call succeeds
    And the car ids are "1005"

  Scenario: Private sellers are left out unless asked for
    When I call "search_cars" with:
      """
      {"fuel": "electric", "query": "renault"}
      """
    Then the call succeeds
    And "total" is "0"
    When I call "search_cars" again with:
      """
      {"fuel": "electric", "query": "renault techno", "include_private": true}
      """
    Then the call succeeds
    And the car ids are "1007"
    And "cars.0.seller_type" is "private"

  Scenario Outline: Sorting
    When I call "search_cars" with:
      """
      {"fuel": "electric", "sort": "<sort>", "limit": 3}
      """
    Then the call succeeds
    And the car ids are "<ids>"

    Examples:
      | sort   | ids            |
      | price  | 1008,1002,1004 |
      | km     | 1005,1001,1004 |
      | year   | 1001,1004,1002 |
      | newest | 1008,1005,1004 |

  Scenario: Paging through results
    When I call "search_cars" with:
      """
      {"limit": 2, "offset": 2}
      """
    Then the call succeeds
    And "total" is "7"
    And "returned" is "2"
    And "offset" is "2"
    And the car ids are "1002,1004"
    When I call "search_cars" again with:
      """
      {"limit": 500, "offset": 50}
      """
    Then the call succeeds
    And "returned" is "0"
    And "cars" has 0 items

  Scenario: A broad search stops after the page limit and says so
    Given the site has 150 extra electric cars from "Bulk Dealer" in 2500
    And searches read at most 1 page of results
    When I call "search_cars" with:
      """
      {"fuel": "electric"}
      """
    Then the call succeeds
    And "truncated" is "true"
    And "scanned" is "100"
    And "site_total" is "157"
    And "notes" contains "only the first 100 of 157"

  Scenario: All result pages are read
    Given the site has 150 extra electric cars from "Bulk Dealer" in 2500
    When I call "search_cars" with:
      """
      {"fuel": "electric", "limit": 1}
      """
    Then the call succeeds
    And "scanned" is "157"
    And "truncated" is absent
    And the site was asked for "/nl/aanbod/__data.json?fuel_type=2&page=2&per_page=100"

  Scenario Outline: The title does not repeat make and model from the version
    Given the site has a car "<make>" "<model>" with version "<version>"
    When I call "search_cars" with:
      """
      {"query": "zz"}
      """
    Then the call succeeds
    And "cars.0.title" is "<title>"
    And "cars.0.version" is "<version>"

    Examples:
      | make     | model    | version                             | title                                    |
      | DFSK     | Seres 3  | DFSK Seres 3 full electric zz       | DFSK Seres 3 full electric zz            |
      | Mercedes | EQA      | EQA 250+ zz                         | Mercedes EQA 250+ zz                     |
      | Kia      | EV3      | Kia EV3 GT-Line zz                  | Kia EV3 GT-Line zz                       |
      | Kia      | EV3      | EV3zz Earth                         | Kia EV3 EV3zz Earth                      |
      | Kia      | EV3      | kia ev3 zz                          | Kia EV3 zz                               |

  Scenario: Cars that share a dedup key are flagged
    Given the site has 2 extra electric cars from "Bulk Dealer" in 2500
    When I call "search_cars" with:
      """
      {"make": "kia", "model": "niro"}
      """
    Then the call succeeds
    And "total" is "2"
    And "cars.0.dedup.key" is "kia|niro|2024-01|1000|20000|2500"
    And "cars.0.dedup.shared_by" is "2"
    And "cars.1.dedup.shared_by" is "2"
    And "notes" contains "prefer vin or carpass_id"

  Scenario: A unique dedup key is not flagged
    When I call "search_cars" with:
      """
      {"make": "kia"}
      """
    Then the call succeeds
    And "cars.0.dedup.shared_by" is absent
    And "notes" is absent

  Scenario: Repeated searches are served from the cache
    When I call "search_cars" with:
      """
      {"fuel": "electric"}
      """
    And I call "search_cars" again with:
      """
      {"fuel": "electric", "sort": "km"}
      """
    Then the call succeeds
    And the site received 1 request

  Scenario Outline: Invalid arguments are rejected
    When I call "search_cars" with:
      """
      <args>
      """
    Then the call fails with "<error>"

    Examples:
      | args                                | error                     |
      | {"fuel": "steam"}                   | unknown fuel              |
      | {"condition": "broken"}             | unknown condition         |
      | {"price_max": -1}                   | must not be negative      |
      | {"postcode": "0000"}                | unknown Belgian postcode  |
      | {"radius_km": 20}                   | radius_km needs a postcode |
      | {"sort": "distance"}                | sort=distance needs a postcode |
      | {"sort": "colour"}                  | unknown sort              |
      | {"make": "Trabant"}                 | unknown make              |

  Scenario: Site errors are reported
    Given the site answers HTTP 503
    When I call "search_cars" with:
      """
      {"fuel": "electric"}
      """
    Then the call fails with "HTTP 503"
