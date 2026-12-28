@server
Feature: MCP server
  As an MCP client
  I want to discover read-only tools
  So that I can search vroom.be safely

  Scenario: The server lists its read-only tools
    When I list the tools
    Then the tools are "get_car,search_cars"
    And the server reports name "vroom" and version "dev"
    And the server instructions mention "untrusted"
