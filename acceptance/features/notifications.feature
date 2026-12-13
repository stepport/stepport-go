@needs-notifications
Feature: Notify customers after authorization

  Background:
    Given I generate a UUID as "customerId"
    And the HTTP mock "get-customer" is enabled
    And the HTTP mock "notify-customer" is enabled

  @P14
  Scenario: Deliver a notification for the authorized payment
    Given the HTTP mock "authorize-payment" is enabled
    When I send an HTTP request to "create-payment" using "requests/payment.json"
    Then the HTTP response status should be 201
    And I save the HTTP response field "$.id" as "paymentId"
    And the HTTP mock "notify-customer" should receive a call within "2s"
    And the HTTP mock "notify-customer" request field "$.paymentId" should equal "${paymentId}"

  @P15
  Scenario: Suppress authorization notifications for declined payments
    Given the HTTP mock "decline-payment" is enabled
    When I send an HTTP request to "create-payment" using "requests/payment.json"
    Then the HTTP response field "$.status" should equal "DECLINED"
    And the HTTP mock "notify-customer" should receive no calls for "2s"
