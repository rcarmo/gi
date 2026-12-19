@classic
Feature: v4 Settings workbench placement
  Settings opens in a work tab. It does not lock the application under a backdrop.

  @ux-settings-layering-001 @cap-settings-dialog
  Scenario: Settings occupies a work tab without a backdrop
    When I open Settings
    Then the Settings tab should be selected in the work area
    And no backdrop should make the rest of the application inert

  @ux-settings-layering-002 @cap-settings-dialog
  Scenario: Settings fits within the workbench viewport
    When I open Settings
    Then the visible Settings region should fit within the viewport
    And the workbench should have no horizontal overflow

  @ux-settings-layering-003 @cap-settings-dialog
  Scenario: Settings survives switching between work tabs
    Given I have Plan and Settings open
    And I select Appearance in Settings
    When I switch to Plan and back to Settings
    Then Appearance should still be selected
    And closing Settings should return me to Plan

  @ux-settings-layering-004 @cap-settings-dialog
  Scenario: Explorer remains available after closing Settings
    When I open and close the Settings tab
    Then I can open Explorer and use its controls
