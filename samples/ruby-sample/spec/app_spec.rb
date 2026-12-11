ENV["RACK_ENV"] = "test"

require "rack/test"
require_relative "../app"

RSpec.describe SampleApp do
  include Rack::Test::Methods

  def app
    SampleApp
  end

  def body
    JSON.parse(last_response.body)
  end

  it "returns service information" do
    get "/"
    expect(last_response).to be_ok
    expect(body).to eq("status" => "Hello, Ubuntu!", "service" => "ruby-sample")
  end

  it "reports health" do
    get "/health"
    expect(last_response).to be_ok
    expect(body).to eq("status" => "healthy")
  end

  it "greets a provided name" do
    get "/api/greeting", name: "ada"
    expect(last_response).to be_ok
    expect(body["content"]).to eq("Hello, Ada!")
    expect(body["id"]).to be >= 1
  end

  it "falls back to World for a blank name" do
    get "/api/greeting", name: "  "
    expect(body["content"]).to eq("Hello, World!")
  end
end
